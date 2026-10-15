# 설계 채팅을 실시간 작업 대화로 바꾼다 (chat-experience)

설계 채팅과 초안 패널을 승인한 시안대로 정돈하고, 생성 중 답변·결정 카드·메시지 큐와 끼어들기를 실제 designer 실행 상태에 연결한다.

## 0. 결과

- 원래 요청: Claude Code/Codex Windows 앱의 좋은 채팅 경험을 Theora에 가져오고 싶다. 합의된 시안대로 초안을 작성·리뷰·Goal 등록하되 실시간 응답, 결정 카드, 메시지 큐와 끼어들기까지 포함한다(2026-10-15 사용자 요청).
- 승인된 범위는 **설계 채팅과 초안 패널**이다. 바깥 사이드바·프로젝트/Task 화면·다른 frontend는 바꾸지 않는다. 실행 단계까지 디자인을 재해석하지 않도록 §12에 승인 시안의 핵심 배치·스타일 발췌와 원본 식별 정보를 포함한다.
- 입력 내부: + 왼쪽, textarea 가운데, 보내기 오른쪽. 한 줄은 같은 줄, 여러 줄은 버튼 하단 정렬. 보내기는 공백 아닌 text 또는 첨부가 있을 때만 보인다. 설정은 밖이며 왼쪽은 큐/끼어들기, 오른쪽은 Fast→모델→추론이다. 모델 chevron은 없다. 검색 dropdown, 모델별 xhigh/max/ultra까지의 추론 range, Fast 번개 토글을 쓴다.
- 큐 입력은 대화에 즉시 나타나며 메시지 하단 작은 지금 보내기/수정/취소로 제어한다. 지금 보내기는 현재 안전 경계에서 반영하며 provider 호출을 강제 끊는 약속은 하지 않는다.
- 결정 카드는 추천 표시와 항상 가능한 직접 입력을 제공한다. 답하기 전 같은 대화의 생성/자동 큐 전송과 일반 composer는 막는다. 작성 초안/첨부/큐와 다른 대화·Goal은 보존한다. 카드 답은 기존 큐보다 먼저 모델에게 전달한다.
- 응답 완료 시각·소요·실제 응답 모델·입력/출력/캐시·마지막 완료 요청 context와 누적 사용량은 현재 Theora 필드만 쓴다. 완료된 문자열을 타이핑하는 연출, 하드코딩 모델 지원, 가짜 token/context는 production에 없다.
- 판정은 §9의 channel로 지연을 제어한 provider/HTTP 검사와 실제 화면 확인이다. 설계 리뷰 시 이 검사들은 계획이며 실행 PASS가 아니다. 현재 시안 검증과 실제 provider 수용 검증도 구분한다.

## 1. 부족한 것

1-1. 기존 화면에는 첨부·모델·중지·읽기 위치 보존이 있지만 승인된 배치와 카드가 없다. 재사용 경계는 `cmd/theora/console/design.js:26–27,75–121,175–191`, 실제 metadata는 같은 파일 `7–16,46–59`다.
1-2. `core/codex/stream.go:65–69`는 완료 이벤트 외 delta를 버리며 `core/claude/decode.go:124–159`는 내부에서 모은다. `core/agent/types.go:24–26`의 Complete는 최종 Response만 반환한다.
1-3. 최종 답은 `core/agent/designer.go:26–32,56–63,82–95`의 검증되는 reply(text)다. `core/engine/designer.go:170–179,250–263`에서 run 뒤 저장하므로 일반 text delta만 연결하면 실제 최종 답 스트림이 빠진다.
1-4. 전역 `/events`는 changed/engine 신호뿐(`cmd/theora/console_events.go:50–79`)이고 진행 로그는 `design.js:289–302`의 2초 조회다. 브라우저에 안전한 부분 답을 보내는 chat별 projection이 없다.
1-5. `core/store/design_chats.go:99,156,164,290`의 answer/error 기반 pending은 새 입력을 막고 최소 id를 실행한다. 이것만으로 queue·active·choice를 표현할 수 없다.
1-6. `core/engine/designer_continue.go:159–174`는 생성 id로 직전 턴을 정한다. `designer_packet.go:26–40`, `core/store/design_attachments.go:105`의 TurnID 비교는 승격 뒤 미전송 첨부를 노출할 수 있다.
1-7. `core/agent/loop.go:68–100,179–213,322–357`에는 진행 중 새 입력을 읽는 경계 hook이 없다. 기존 tool 순차 실행과 terminal 뒤 호출 제거를 재사용한다.
1-8. `core/store/design_decisions.go:22–25,57–120`은 일반 질문이 아닌 초안삭제 확인이다. 새 카드가 이 경로를 이용하면 안 된다.
1-9. `cmd/theora/console_design.go:174`, `core/store/design_chats.go:122`는 text를 필수로 요구한다. 현재 첨부 MIME/크기/UTF-8 검증과 transaction은 재사용하되 첨부만 입력도 수용해야 한다.
1-10. `cmd/theora/console_settings.go:104–113,230–250` 목록은 id/context/listed뿐이고 `core/codex/catalog.go:23–42`는 context만 읽는다. `design.js:19`는 provider별 effort 고정 목록이다. `core/engine/designer.go:103`은 explicit 선택에서 ServiceTier를 지운다. Request의 tier 전달 기반은 `core/codex/types.go:239–240`에 있다.
1-11. `core/engine/design_review.go:35–43,152–169`의 원본/메시지 선택과 `255–297`의 PASS 뒤 등록 경계를 새 입력과 맞춰야 한다. `core/store/design_reviews.go:32–44,71`의 원자 답/후속 턴과 등록 성공 처리를 재사용한다.
1-12. 기존 `console_design_*`, designer stop/continue/attach·provider retry tests는 개별 동작의 기반이다. 합의한 큐→끼어들기→결정→답→실시간 완료의 연결 동작 검증은 없다. 운영 상태를 읽었을 때 별도 Goal check-evidence/required-checks가 실행 중이었으며, 이 Goal은 그 작업을 수정하거나 중지하지 않는다.

## 2. 화면과 사용자 동작

정본은 이 문서의 계약과 §12의 참조다. 시안 바깥 프레임과 테스트 버튼·예시 문장은 구현 대상이 아니다. 기존 디자인 화면의 목록/대화/초안 구조와 light/dark 테마를 유지하고 중앙 채팅·초안만 적용한다. 초안의 설계/Task/JSON 기능, 등록 후 읽기 전용, 모델/첨부 검증, 정상/에러/중지 표현을 없애지 않는다.

입력 DOM은 같은 대화 갱신 중 연결을 유지한다. delta 하나마다 전체 innerHTML을 바꾸지 않는다. 작성값·selection·포커스·한글 composition·첨부 preview는 그대로이며 전송 성공 때도 그 전송이 소비한 값만 지운다. IME 조합 중 Enter/클릭을 완료 전송으로 잘못 처리하지 않는다. Enter 전송, Shift+Enter 줄바꿈, Ctrl+Enter도 기존 동작을 유지한다. 공백만+첨부 없음은 보내기 숨김/서버 거부, 첨부만은 실제 첨부 입력이며 임의 사용자 문장을 만들어 넣지 않는다.

아래를 읽고 있으면 새 응답을 따라가고, 위를 읽는 중이면 anchor를 유지하며 새 응답 이동 동작을 제공한다. tool 실행은 기존 ToolCall/ToolResult를 접을 수 있는 상태로 보여준다. private reasoning·raw tool JSON은 UI 위젯이 아니다. 완료 metadata는 저장된 실제 필드가 정본이며 미측정/창 크기 미확인/선택 모델 변경 안내를 유지한다. 큐의 모델 선택과 실제 answered_model을 혼동하지 않는다.

## 3. 모델·추론·Fast

기존 모델 조회/cache를 확장한다. 모델별 reasoning 지원 배열과 service tier id를 공개 metadata에서 읽고 서버가 후보·지원 상태를 함께 제공한다. `low, medium, high, xhigh, max, ultra` 중 **해당 모델에 실제 확인된 값**만 그 순서로 표시한다. 모르는 provider/model에 시안의 목록을 복사하지 않는다. capability 없음/조회 실패는 미확인으로 설명하고 새 임의 선택을 보내지 않는다. capability가 미확인이라는 이유만으로 기존에 저장된 역할/턴 선택을 이용한 정상 전송까지 막지 않는다. 미확인 slider는 현재 선택값과 미확인 상태를 보여주고 변경만 비활성화하며, 명시적인 새 상위 effort/Fast 선택은 확인된 지원이 있을 때만 제공한다. 기존 저장 선택은 지우거나 몰래 downgrade하지 않는다; 새 전송이 불가능하면 오류와 편집 경로를 남긴다.

Fast는 추론 강도와 독립이다. catalog에서 지원되는 Fast tier의 **실제 id**를 사용한다(현재 Theora의 Codex priority 경로를 재사용하며 문자열 fast를 추측해서 보내지 않는다). off는 explicit default, on은 확인된 tier다. 추가 사용량 가능성을 짧게 알리고 고정 배수/속도 보장은 하지 않는다. 모델 전환으로 선택이 지원되지 않으면 다음 전송 전에 보이는 기본 선택으로 바꾸고 알리되 이미 수용된 메시지 snapshot은 바꾸지 않는다.

전송 snapshot은 provider/model/effort/service_tier/context window와 본문/검증된 첨부다. composer의 다음 설정은 이미 수용한 큐/steer/결정 답을 소급 수정하지 않는다. queue edit만 version CAS로 snapshot을 교체한다. composer 선택이 독립 reviewer 역할 모델을 바꾸지 않는다. role/config 파일·계정 자격 파일은 이 Goal의 개발 작업에서 수정하지 않는다.

## 4. 저장 상태·큐·입력 API

새 테이블 없이 `design_turns`에 `delivery TEXT NOT NULL DEFAULT 'ready'`, `request_id TEXT NOT NULL DEFAULT ''`, `request_hash TEXT NOT NULL DEFAULT ''`, `accepts_choices INTEGER NOT NULL DEFAULT 0`, `edit_version INTEGER NOT NULL DEFAULT 0`, `previous_turn_id INTEGER`, `source_turn_id INTEGER`, `decision TEXT`를 더한다. `design_chats`에는 `last_design_turn_id INTEGER`, `queue_paused INTEGER NOT NULL DEFAULT 0`, `registering_turn_id INTEGER`를 더한다. 기존 answer/error/answered_at는 답변 이력 정본이다. 실제 SQL schema와 DESIGN §5를 같은 Task에서 갱신한다.

delivery는 ready/queued/steer/running/done/cancelled/steered다. 옛 완료·오류 턴은 done, 연결된 열린 run의 턴은 running, 나머지 미답 턴은 ready로 멱등 백필한다. 기존 실행 턴의 predecessor는 실제 run/완료 이력과 id로 일관되게 채우며 미실행 행을 연결하지 않는다. 마지막 정상 designer 턴을 last_design_turn_id로 채운다. additive 열 추가·동시 Open·partial unique index 생성은 기존 store 초기화 규칙을 따르고 DB 삭제·기존 답/첨부 손실은 금지다. `request_id<>''`의 global unique index로 chat 0 첫 전송의 중복도 막는다. request_hash는 새 입력을 최초 수용할 때 한 번 저장하며 edit/cancel/promote로 바꾸지 않는다. accepts_choices는 해당 입력을 보낸 클라이언트의 결정 카드 표시·답변 계약 수용 여부다. 옛 행과 누락된 요청 필드는 false이며 기존 모델 설정 JSON에 섞지 않는다.

source_turn_id 전환은 queue 공개보다 먼저 끝낸다. `delivery-schema`에서 현재 `AnswerDesignTurnThen` 등 review/revise를 만드는 모든 writer가 같은 transaction에 직접 부모 turn id와 부모 accepts_choices를 기록하도록 바꾼다. 같은 단계의 writer transaction 백필은 source NULL인 옛 review에 대해 **그때 기존 코드가 쓰던 동일 chat의 직전 turn**과 그 등록 제안, 옛 revise에 대해 직전 review와 결과를 확인하여 source를 한 번 확정한다. source-only reader로 바꾸기 전 `registration-order`에서도 NULL인 옛 follow-up을 같은 판정으로 보충한다. 이는 queue가 노출되기 전 구 형식 전환에만 허용되는 백필이며 새 runtime의 ordinal fallback이 아니다. 부모/제안이 없거나 kind가 맞지 않아 출처가 확인되지 않으면 그 행을 자동 실행·등록하지 않고 원본을 유지한 명시적인 대기 오류로 보고한다. 이미 채운 source는 재open으로 다시 쓰지 않는다. 기존 pending review, pending revise, 두 단계 사이 old writer가 만든 행, 동시 Open을 fixture로 확인한다.

입력 수용은 본문/첨부/model·request_id와 chat 생성까지 같은 SQLite writer transaction이다. request_id 조회와 불변 request_hash 비교를 현재 model capability/설정 재해석보다 먼저 한다. hash 입력은 최초 요청의 정규화된 client 의도다: 요청의 chat 값(첫 전송은 0), mode의 명시/기본값 정규화, 원문 text, 순서가 있는 첨부의 이름·MIME·검증된 bytes digest, 요청에 명시한 model/effort/tier/context 값 또는 생략 표식, accepts_choices, 결정 답이면 source와 선택/free-text를 포함한다. JSON key 순서·공백은 정규화하고 첨부 순서와 실제 본문 공백은 유지한다. 서버가 기본값으로 해석한 effective model snapshot은 별도 현재 값이며 원래 hash를 바꾸지 않는다. 같은 id+같은 최초 의도는 큐가 수정·취소·승격됐어도 기존 chat/turn과 **현재 상태/수정값**을 반환하며 다시 enqueue하지 않는다. 다른 최초 의도는 409다. 클라이언트는 첫 POST의 수용 결과를 알기 전 chat 0과 request body를 바꿔 재시도하지 않는다. 빈 legacy request id는 기존 일반 send에만 허용하고 새 queue/steer/choice에는 필수다. 성공 응답을 잃었어도 새 입력으로 복제하지 않는다.

idle에서 새 입력은 ready다. 실행 중 queue는 queued, steer는 steer다. 우선순위는 결정 답 → 수용된 steer → 명시 ready 사용자 입력 → queued FIFO → 자동 review/revise다. 실제 실행 claim 때만 previous_turn_id와 last_design_turn_id를 확정하고 active turn 중복·pending decision·registering/registered·queue_paused를 다시 검사한다. 후보 조회만으로 실행권을 얻지 않는다. 생성 id가 앞서도 실행하지 않은 queued/cancelled 입력과 첨부는 모델·review packet·continuation에 들어가지 않는다. 최신 # Turn과 이미지 한도·compaction 규칙은 유지한다.

큐 수정은 미실행 queued와 expected edit_version 일치 때만 transaction으로 snapshot을 바꾸고 version을 올린다. 같은 old version+같은 결과의 재전송은 이미 된 결과를 반환할 수 있으며 다른 변경은 409다. 취소는 soft cancelled, 승격은 동일 행을 steer/ready로 바꾸며 첨부·모델은 그대로다. 같은 취소/승격을 재시도해 입력을 복제하지 않는다. 현재 composer에 미전송 글이 있으면 UI의 queue edit은 이를 덮지 않고 먼저 처리하도록 안내한다.

Stop/실패는 현재 입력과 미반영 steer의 상태를 명시하고 queue_paused를 켠다. 기존 큐는 남기고 자동 소비하지 않는다. 이후 사용자의 명시 send/지금 보내기가 pause를 풀고 해당 입력을 우선 보낸다. 등록된 chat은 읽기 전용이며 미처리 입력은 사유와 함께 남긴다. 다른 chat/Goal에는 영향을 주지 않는다.

API는 기존 `/design/send`에 mode(queue|steer), request_id, model snapshot을 확장하고 `/design/queue/edit`, `/design/queue/cancel`, `/design/queue/now`, `/design/choice/answer`를 같은 보호된 POST 경계로 제공한다. GET `/api/design/<chat>`은 delivery/version/source 연결·pending_choice·queue_paused·등록 단계·현재 run을 포함한다. 잘못된 입력은 400, stale/version/잠금 경합은 409, 없는 대상은 기존 404 규칙을 따른다. Origin·content type·길이·첨부 검증을 유지한다. 실패는 입력을 지우지 않고 성공은 서버가 수용한 id로 수렴한다.

## 5. 결정 카드

designer terminal `reply(text, decision?)`에 질문을 더한다. 단, 현재 입력의 영속 accepts_choices=true일 때만 decision schema를 광고하고 결과를 수용한다. false인 입력·옛 UI·이미 열린 옛 탭·옛 queued turn에는 기존 reply 계약을 유지하며, 모델이 임의 decision을 반환해도 tool_error로 거부하고 대기 카드를 저장하지 않는다. 이 값은 UI가 **카드 렌더러와 답 API를 사용하는 판본에서만** 전송하는 요청 능력 협상이며 운영 설정/전역 rollout flag가 아니다. capability는 enqueue/choice 답 때 snapshot으로 남고 재시작 뒤에도 같은 턴에서 유지된다. 내부 revise에는 직접 source의 값을 전달하되 reviewer에는 질문 생산을 허용하지 않는다. decision은 `title`(1–160 rune), 선택 description(0–400 rune), 2–5개 options(`id` 1–40 ASCII 식별자, label 1–120 rune, description 0–400 rune), 정확히 하나의 `recommended` option id를 가진다. 중복 id·잘못된 추천·unknown field·16KiB 초과 객체를 거부한다. 직접 입력 선택은 UI가 항상 제공하며 모델이 없앨 수 없다. 추천은 자동 선택/자동 전송이 아니다. 이 수치는 이 Goal의 입력 경계이며 기존 시스템 측정값이라고 주장하지 않는다.

decision과 draft_action은 같은 reply에 둘 수 없다. 검증된 완성 reply와 decision은 함께 저장되고 run은 종료된다. 질문 대기는 worker/provider 요청을 점유하지 않는다. unresolved 질문은 decision을 가진 source turn에 대한 kind=answer 행이 없는 상태이며 source_turn_id의 answer 부분 unique index로 단일 답을 강제한다. 질문 답은 option id 또는 공백 아닌 free text 중 하나만 수용한다(기존 text 32KiB 상한). transaction에서 질문 소유 chat/source·미소비·client request id를 대조하고 kind=answer 입력 생성과 최우선 ready 지정까지 함께 commit한다.

pending 동안 main composer/첨부·일반 send·큐 edit/now·새 draft 쓰기·review/register 시작은 거부한다. 큐 취소, 이전 메시지·초안 읽기, 앞으로 보낼 모델 설정은 가능하다. 답을 수용하면 이전 작성 초안을 그대로 보여주며 답 완료 뒤 FIFO 큐를 잇는다. 그 답이 새 질문을 만들면 다시 멈춘다. 다른 tab의 늦은 답은 409이며 이미 처리된 같은 request는 성공 결과를 반환한다.

질문 답은 등록/삭제 승인 통로가 아니다. free text의 `초안삭제 r<n>`을 기존 삭제확인 소비기에 넘기지 않고, kind=answer만을 근거로 한 draft_action register/delete는 거부한다. 일반 채팅의 명시 등록 요청→독립 리뷰 PASS→등록 경로는 유지한다. 질문과 답 원문·선택 내용을 후속 designer와 필요한 review packet에 포함한다.

## 6. 끼어들기와 등록 경합

### 6.1 안전 경계

UI는 지금 끼어들기를 “현재 단계가 끝나면 반영”으로 설명한다. 실행 중 provider/tool을 강제로 중단해 입력을 주입하지 않는다. optional boundary callback은 본 모델 요청 직전, 완료 응답에서 tool을 실행하기 전, 각 tool 뒤, terminal 확정 전에 새 입력을 확인한다. shared Client나 전역 상태에 두지 않는다. 끝난 tool 결과는 보존하고 아직 실행하지 않은 호출은 제거한다.

먼저 수용된 steer가 있으면 현재 turn을 steered로 닫고 run result에 방향 변경을 명시한다. 기존 UI/재시작도 pending으로 오해하지 않도록 answered_at와 “추가 지시를 반영해 이어서 진행합니다.”라는 상태 문장을 남기되 새 UI는 이것을 최종 모델 답/성공 완료로 꾸미지 않는다. 실제 사용량은 해당 run에 한 번만 남는다. 다음 우선 입력을 새 run에서 기존 conversation으로 이어가며 queued 첨부를 섞지 않는다. 반영 대기와 실제 반영은 구분하고, UI의 반영됨은 새 run의 첫 본 model_request 기록을 기준으로 한다.

terminal reply/decision/save_draft와 지시가 경쟁하면 마지막 store transaction에서 새 입력을 재확인한다. 새 지시가 먼저 수용됐으면 이전 terminal 제안이 이를 덮지 못한다. terminal commit이 먼저면 지시는 다음 ready 입력이 된다. 취소/방향 변경 뒤의 늦은 저장은 거부한다. provider 네트워크 호출 자체의 crash 후 exactly-once는 보장하지 않으며 보장은 입력 수용과 DB 전이에 둔다.

### 6.2 독립 리뷰와 Goal 등록

review/revise의 원본은 source_turn_id로 정하고 생성 id 바로 앞을 추정하지 않는다. reviewer에게 사용자 steering을 판단 지시로 넣지 않는다. 새 입력은 안전 경계에서 리뷰를 끝내고 designer에게 전달하며 수정된 판본이 새 리뷰를 받는다. 일반 queued 입력만 있어도 이전 등록 제안/PASS가 그 입력을 버리고 등록하면 안 된다. 먼저 입력을 처리하고 필요한 새 명시 등록 요청을 받는다.

등록 본체를 부르기 전에 한 writer transaction에서 unresolved choice·미전송 사용자 입력·stop·판본을 다시 보고 registering_turn_id를 설정한다. 먼저 입력이 수용됐으면 등록을 시작하지 않는다. 잠금 이후 새 send/queue/stop에는 등록 진행 상태를 설명하고 기존 “PASS 뒤 등록 결과 우선” 계약을 유지한다. 외부 등록 중 DB transaction을 잡고 있지 않는다. 옛 UI가 정리하는 registering_revision은 새 잠금으로 재사용하지 않는다. 재시작은 기존 등록 결과/내용 대조를 따르며 알 수 없는 외부 결과를 자동 중복 등록하지 않는다.

## 7. 실제 응답 스트리밍

### 7.1 공급자와 요청 경계

기존 Complete(ctx, Request)→Response와 usage/Tried는 유지한다. Request의 선택적 observer는 request JSON에서 제외되며 실제 target/model과 transport attempt 시작/조각/무효화를 전달한다. xAI는 Codex Responses client를 공유한다. Claude는 기존 Messages hook을 확장한다. nil observer와 다른 역할은 기존 결과와 같다.

agent는 본 요청마다 run 내부 request 번호를 올리고, 실제 HTTP stream이 시작될 때마다 account/model fallback까지 포함한 attempt 번호를 올린다. identity는 chat/turn/run/request/attempt/item이며 provider item id만으로 식별하지 않는다. broken/overloaded/incomplete/cancel/rejected 시 preview를 무효화한 뒤 기존 retry 정책을 따른다. observer/Sink 저장 오류는 provider 장애로 분류하거나 재시도하지 않는다. compaction checkpoint 요청에는 observer가 없다.

### 7.2 공개 preview

일반 assistant text는 진행 설명, `reply` 최상위 text는 미확정 답변이다. 전용 prefix reader는 key 순서·중첩 값·escape·UTF-8·surrogate pair·불완전 문자열을 처리한다. regex나 임의 괄호 덧붙이기로 JSON을 유효하게 꾸미지 않는다. 첫 terminal reply 후보만 preview하며 중복 key/잘못된 JSON/최종 검증 실패는 그 후보를 버린다. private reasoning/signature, raw partial arguments, draft_action·decision의 미완성 JSON, 다른 tool 인자는 저장/전송하지 않는다. partial tool을 실행하지 않는다.

preview는 항목당 256KiB까지 저장하고 넘으면 정적 truncated 상태를 표시한다. 이 상한은 임시 표시의 자원 한계이며 최종 답의 기존 수용 규칙을 줄이지 않는다. 최종 parseDesignReply와 engine의 제안 보정·저장 답이 정본이다. 브라우저는 완성 provider 이벤트만으로 답을 확정하지 않는다.

### 7.3 기존 events에 기록

events.kind CHECK를 늘리거나 테이블을 만들지 않는다. 기존 note payload 안에 `design_stream:{request,attempt,item,kind,op,text}`를 쓴다. kind는 commentary/reply, op는 begin/append/reset/end/truncated 등 정적 허용값이다. 실제 provider/model은 begin에만 별도 식별 필드로 넣는다. chat/turn은 소유 run 연결로 대조한다. 원문 provider error는 넣지 않는다.

첫 안전 조각은 바로, 이후 100ms 또는 4KiB 누적, item/request 종료 때 강제 flush한다(정책 선택, 실측 보장 아님). 늘어나는 전체 답을 매번 저장하지 않고 append fragment를 저장한다. 주입 Clock을 사용하고 새 goroutine/별도 queue/event bus를 만들지 않는다. 이 note는 모델 Items, request 재조립, compaction, 모델 응답 횟수·토큰 집계에 섞이지 않는다. 일반 로그 renderer는 presentation note를 tool 행으로 반복 표시하지 않되 raw cursor를 전진시킨다.

### 7.4 UI 프로세스까지 전달

UI와 engine은 별도 프로세스이므로 SQLite를 경계로 한다. `/api/design/stream/<chat>?turn=<turn>&run=<run>&after=<seq>` SSE는 해당 chat/turn/run 연결을 검증하고 필요한 안전 note와 complete tool 상태 projection만 반환한다. 같은 reserved designer Task를 쓴다는 이유로 다른 chat run을 허용하지 않는다. SQL은 run+seq를 좁혀 bounded batch(최대 200행)로 읽고 활성 중 100–200ms 정도로 확인한다. reader를 열 때 현재 연결된 run의 note를 bounded 순회해 preview+현재 cursor snapshot으로 시작한다. 큰 request/response payload는 전송하지 않는다.

SSE id는 seq, 재접속은 Last-Event-ID/after다. 클라이언트는 중복 seq와 오래된 identity를 버리고 새 attempt에서 기존 preview를 지운다. 끝난 turn/new run/restart/Stop/steered/choice에서 이전 연결을 닫고 authoritative chat snapshot을 읽는다. terminal answer·metadata는 저장값으로 한 번 교체한다. 전역 /events는 기존 용도로 유지한다. request ctx 취소/화면 이탈에서 연결과 timer를 정리하고 SSE write deadline/keepalive는 기존 패턴을 따른다. 잘못된 cursor/소유권은 400/404/409로 명시하며 실패 때 완료된 답을 지우지 않는다.

## 8. 중간 병합·재기동·기존 데이터

각 Task 뒤 tree는 빌드/기존 동작이 가능해야 한다. 먼저 additive state와 dormant consumer, 다음 queue admission/등록 경합과 API, 그 뒤 UI를 연결한다. 질문 생산자인 reply schema/parse 수용/역할 안내와 새 UI의 accepts_choices 전송은 마지막 chat-choice-ui Task에서 연결하되, **같은 커밋을 runtime 소비자 준비의 증거로 삼지 않는다**. 엔진 교체는 실행 중 UI를 교체하지 않고 새 UI가 떠도 옛 탭 JS는 남을 수 있다. 따라서 §5의 입력별 capability가 실제 활성화 조건이다. 새 UI 서버가 답 endpoint를 제공하며 이를 이용하는 새 페이지/API 클라이언트만 true를 보낸다. 옛 UI 서버는 새 flag를 보내지 않고, 옛 탭은 새 서버와 통신하더라도 false이므로 기존 대화를 계속할 수 있다. 다른 새 클라이언트가 만든 pending 카드에 옛 탭이 일반 send를 시도하면 새 서버는 409와 화면 새로고침/카드 답 안내를 반환한다. 단순 운영 설정 flag나 최종 수용 단계의 재시작으로 이 계약을 대신하지 않는다.

새 명령/field가 없는 옛 정상 입력은 계속 작동한다. migration은 live DB 삭제가 아니라 old-format fixture의 동시 Open/reopen으로 검증한다. engine 재시작 시 영속 질문/큐/요청 id는 유지하며 running을 기존 reset 계약으로 새 run에 연결한다. 이전 preview를 새 run에 붙이지 않는다. UI도 새 binary/assets가 실제 떠 있는지 수용 단계에서 확인하고 필요하면 운영자에게 정상 재시작을 요청한다. 개발 테스트가 실제 운영 프로세스를 재시작하지 않는다.

## 9. 검증과 완료 조건

- provider fixture는 terminal을 channel로 막아 둔 동안 두 안전 조각이 observer와 SSE client에 먼저 도착했음을 단언한다. 최종 문자열만 검사하거나 timer 타이핑으로 대체하면 실패다.
- 오류/재시도/다른 계정·모델/Stop/engine 재시작/브라우저 단절 뒤 텍스트 중복·다른 chat 유입·가짜 완료·usage 중복이 없어야 한다. 조각을 받은 뒤 store를 다시 열어도 projection이 같아야 한다.
- queue edit/claim/cancel/promote와 두 tab 답변, terminal/steer, 등록/input의 race는 실제 store transaction 결과와 새 provider 입력을 함께 검사한다. 미전송·취소 text/이미지가 모든 fresh/continued/review 경로에 없음을 검사한다.
- 선택 카드→답→이전 queue, 답→새 카드, Stop→queue 유지, attachment-only, response 실패→입력 보존, 선택 모델 변경→기존 snapshot 불변, unsupported Fast/상위 effort, 첫 POST 응답 손실, 중복 클릭·reload를 포함한다.
- 실제 embedded JS/CSS를 격리된 HTTP/SSE fixture로 서비스하고 desktop 및 375~390px, light/dark에서 본다. 입력 한/여러 줄의 +/send 정렬, 조건부 send, 좌측 queue/steer와 우측 설정, 초안 탭, 기존 metadata, 읽기 anchor, keyboard/focus/스크린리더 이름을 확인한다. 실제 OS 한글 IME는 별도로 확인한다; 합성 composition은 그 대체가 아니다. agent 실행 환경에는 브라우저·OS IME가 없으므로 이 화면·IME 확인은 Goal 완료 뒤 운영자가 실제 콘솔에서 하고, 결함은 후속 Goal로 고친다.
- Task마다 focused 검사만, 전체 검사는 gate가 한다. 수용 보고에 원문·환경·이미지와 미확인을 적는다. live provider 요청은 기존 THEORA_LIVE 절차와 실제 사용 가능한 계정 범위에서만 하며 계정 부재/미실행을 PASS로 쓰지 않는다. 디자인 리뷰에는 아직 구현되지 않은 테스트의 실행을 요구하지 않는다.
- 기존 데이터·draft revision·등록 independent-review 경계·다른 chat/Goal 실행이 유지되어야 한다. old UI 입력/new UI 입력/열린 옛 탭/재시작된 queued 입력의 질문 허용 차이, old pending review/revise의 source 백필, 큐 edit 뒤 최초 POST 재시도와 다른 payload 충돌을 명시적으로 검사한다. 마지막 goal-review가 요구 전체와 Task 간 연결을 확인한다. browser/IME를 실행할 수 없으면 ask_user로 묻지 않는다. 실제 embedded JS를 실행하는 Node DOM fixture로 가능한 동작을 검증하고, 화면·IME 항목은 제출 요약과 evidence에 "미확인 — Goal 완료 뒤 운영자 확인"으로 적는다. Task·Goal 리뷰는 이 미실행을 결함으로 보지 않으며, 관찰 없는 PASS는 쓰지 않는다.

## 10. 하지 않는 것

바깥 앱 shell/Sidebar·다른 화면 redesign, 새 frontend framework/의존성, 범용 interrupt/event bus, 음성 통화, 구현 Task들의 사용자 메시지 큐, 임의 실행 tool/권한 확대, hidden reasoning 노출, 완료 답 타이핑 연출, 시안 예시 모델/수치의 하드코딩, 운영 DB·설정·자격 수정/삭제, main 직접 commit/push는 하지 않는다. 실제 실행 중 API의 즉시 취소/재요청 기반 steering은 이 Goal이 약속하지 않는다. 사용자 허용의 직접 수정 예외는 엔진 경로로 올바른 결과가 안 나오는 구체적 근거가 있을 때만 판단하며 지금은 그 근거가 없어 정상 Goal 경로를 사용한다.

## 11. Task

아래 크기는 견적이며 측정치가 아니다. 허용 경로는 glob이 아닌 prefix다. 변경 목록·계약 때문에 깨진 기존 fixture의 딸린 수정은 §3.5를 따른다. goal-review는 JSON에 직접 넣지 않고 엔진이 등록 시 덧붙인다.

### 1. model-capabilities

**`model-capabilities` — 모델별 추론과 Fast 지원 정보를 읽는다** (production 약 220줄 추정) — 읽을 절: 이 설계 §3, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-10.

기존 Codex catalog 조회·consoleModelChoices 경계를 확장해 모델별 지원 reasoning effort와 service tier를 같은 목록 응답에 넣는다. 기존 context-window 호출자는 같은 결과를 유지한다. Claude/xAI도 현재 연결에서 확인한 capability만 표시하며, 이름 패턴으로 max·ultra·Fast를 추측하지 않는다. capability 없음과 지원 목록이 비어 있음, 조회 실패를 구분한다. 이 Task는 표시용 필드 추가만 하며 기존 selector와 전송은 계속 동작한다.

미확인 capability는 기존 설정으로 보내던 정상 입력을 차단하는 근거가 아니다. 확인되지 않은 새 상위 effort/Fast 조작만 막고 현재 저장 선택과 provider의 기존 수용/오류 경계를 유지한다.

완료 조건 테스트: TestConsoleUnknownCapability: 기존 역할 전송 유지·새 임의 상위 선택 비노출 / TestCatalogCapabilities: 기존/신규/미확인 capability와 context 유지 / TestConsoleModelCapabilities: 모델별 순서·지원값·조회 실패와 저장된 모델 유지.

변경 허용 경로: `core/codex/catalog.go` · `core/codex/catalog_test.go` · `core/codex/catalog_capabilities_test.go` · `cmd/theora/console_settings.go` · `cmd/theora/console_model_capabilities_test.go` · `cmd/theora/console_models_test.go` · `cmd/theora/console_model_items_test.go` · `docs/core/design/08-codex.md` · `docs/core/design/17-31-settings-select.md`.

touches: `core/codex/catalog.go` · `cmd/theora/console_settings.go` · `docs/core/design/08-codex.md` · `docs/core/design/17-31-settings-select.md`. deps: 없음.

brief — 왜: 고정 provider별 목록은 모델별 상위 추론 단계와 Fast 지원을 표현하지 못한다. 무엇을: 확인된 모델 capability를 채팅 선택기에 제공한다. 어떻게: 기존 catalog 읽기와 console 목록을 확장한다.

### 2. delivery-schema

**`delivery-schema` — 기존 대화의 입력·출처 필드를 안전하게 확장한다** (production 약 200줄 추정) — 읽을 절: 이 설계 §4·§5·§8, DESIGN §3·§5. 부족한 것: 1-5, 1-6, 1-11.

새 delivery/request_id/request_hash/accepts_choices/edit_version/previous_turn_id/source_turn_id/decision과 chat 상태 열을 additive migration으로 넣는다. global request id와 질문 source의 부분 unique index를 만들고 기존 실행/완료 상태·predecessor를 멱등 백필한다. 원래부터 request id가 없던 행은 빈 hash/false capability로 남긴다. 기존 review/revise writer는 직접 source와 부모 capability를 같은 transaction에 기록한다. §4의 구 형식 source 백필과 확인할 수 없는 출처의 대기 처리를 구현한다. 기존 normal send와 옛 UI가 계속 동작하며 새 queue/질문 schema는 공개하지 않는다. schema.sql과 DESIGN §5를 함께 맞춘다.

완료 조건 테스트: TestDesignDeliveryFields: 옛 DB·재open·동시 Open·기존 답/첨부 보존 / TestDesignSourceBackfill: old pending review/revise·중간 old writer 행·다른 chat의 id 개입·출처 불명·source 재작성 없음 / TestDesignOldClientFields: 기존 입력은 accepts_choices=false이고 기존 동작 유지.

변경 허용 경로: `core/store/schema.sql` · `core/store/seq.go` · `core/store/design_chats.go` · `core/store/design_reviews.go` · `core/store/design_fields.go` · `core/store/design_fields_test.go` · `core/store/design_reviews_test.go` · `docs/core/design/05-storage.md`.

touches: `core/store/schema.sql` · `core/store/seq.go` · `core/store/design_chats.go` · `core/store/design_reviews.go` · `core/store/design_fields.go` · `docs/core/design/05-storage.md`. deps: 없음.

brief — 왜: 새 상태를 넣으면서 기존 대화의 실행과 리뷰 연결을 잃으면 안 된다. 무엇을: 기존 데이터와 writer를 먼저 새 필드 계약에 맞춘다. 어떻게: 기존 additive Open migration과 source 기록 transaction을 확장한다.

### 3. delivery-store

**`delivery-store` — 대기 입력과 실제 실행 순서를 저장한다** (production 약 230줄 추정) — 읽을 절: 이 설계 §4·§8, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-5, 1-9.

선행 delivery-schema의 열·관계를 사용해 §4의 입력 수용/queue CRUD를 구현한다. text+첨부+model snapshot+request_id와 첫 chat 생성은 한 transaction이다. 첨부만 수용하고 완전 빈 입력만 거부한다. queue edit/cancel/promote는 edit_version과 미실행 상태를 CAS한다. 이 단계에서는 기존 보통 send/dispatch의 의미를 유지하고 새 queue API를 노출하지 않는다. schema와 old-row 전환을 다시 구현하지 않는다.

불변 request_hash를 기준으로 최초 요청의 재시도를 판별한다. 수정된 현재 snapshot을 최초 의도 비교에 재사용하지 않는다.

완료 조건 테스트: TestDesignQueueRetryAfterEdit: 원 요청 재시도는 수정된 현재 행 반환, 다른 원 의도는 409, 취소/승격/재open 후에도 재입력 없음 / TestDesignQueueAtomic: 첫 전송 재시도·다른 payload 충돌·첨부 원자성 / TestDesignQueueEditRace: claim/수정/취소/승격 단일 승자.

변경 허용 경로: `core/store/design_chats.go` · `core/store/design_attachments.go` · `core/store/design_delivery.go` · `core/store/design_delivery_test.go` · `core/store/design_chats_test.go` · `core/store/design_attachments_test.go`.

touches: `core/store/design_chats.go` · `core/store/design_attachments.go` · `core/store/design_delivery.go`. deps: `delivery-schema`.

brief — 왜: 현재 pending 한 값으로는 대기열과 실행 입력을 구분할 수 없다. 무엇을: 입력과 첨부를 잃지 않는 영속 대기열을 만든다. 어떻게: 기존 design 행과 SQLite 쓰기 transaction을 확장한다.

### 4. delivery-dispatch

**`delivery-dispatch` — 대기 입력을 실제 실행 순서대로 잇는다** (production 약 260줄 추정) — 읽을 절: 이 설계 §4·§8, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-6.

후보 조회 뒤 claim에서 chat 잠금·우선순위·다른 active turn을 재검사하고 previous_turn_id/last_design_turn_id를 확정한다. designer continuation·fresh packet·첨부 선택은 생성 id 비교 대신 실제 실행한 predecessor chain과 이번 입력만 쓴다. Stop/실패는 큐를 보존하고 queue_paused를 켠다. 재시작은 기존 run reset과 연결하며 승인된 입력을 분실하거나 동시에 두 번 dispatch하지 않는다. 아직 queue HTTP 기능은 공개하지 않는다.

완료 조건 테스트: TestDesignerQueueOrder: 생성순과 승격 실행순이 달라도 올바른 predecessor / TestDesignerQueueStop: 큐 유지와 명시 동작 전 자동 실행 금지 / TestDesignerQueueAttachments: 미전송·취소 입력과 첨부가 fresh/continued packet에 없음 / TestDesignerQueueRestart: 재open과 새 run에서도 수용 입력 유지.

변경 허용 경로: `core/store/design_delivery.go` · `core/store/design_chats.go` · `core/store/design_stops.go` · `core/store/design_delivery_test.go` · `core/engine/designer.go` · `core/engine/designer_stop.go` · `core/engine/designer_continue.go` · `core/engine/designer_packet.go` · `core/engine/designer_delivery_test.go` · `core/engine/designer_attach_test.go` · `core/engine/designer_continue_test.go` · `docs/core/design/17-02-continuation.md` · `docs/design/design-chat-flow.md`.

touches: `core/store/design_delivery.go` · `core/store/design_chats.go` · `core/store/design_stops.go` · `core/engine/designer.go` · `core/engine/designer_stop.go` · `core/engine/designer_continue.go` · `core/engine/designer_packet.go` · `docs/core/design/17-02-continuation.md` · `docs/design/design-chat-flow.md`. deps: `delivery-store`.

brief — 왜: 큐 승격 뒤에는 생성 id가 실행 순서를 뜻하지 않는다. 무엇을: 수용한 입력만 순서대로 모델에게 전달한다. 어떻게: 기존 per-chat worker와 continuation에 영속 predecessor를 연결한다.

### 5. steer-boundary

**`steer-boundary` — 끼어들기를 안전한 실행 경계에서 반영한다** (production 약 230줄 추정) — 읽을 절: 이 설계 §6, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-7.

agent.Spec에 선택적인 채팅 경계 검사만 더하고 본 provider 요청 전·완료 뒤 tool 실행 전·각 tool 뒤·terminal commit 전에 검사한다. 수용된 steer가 있으면 끝난 tool 결과는 남기고 미실행 호출을 제거해 현재 designer run을 방향 변경으로 끝낸다. engine은 같은 대화에서 그 입력을 우선 실행하며 기존 continuation을 잇는다. 변경 지시는 reviewer 판단에 주입하지 않는다. 아직 일반 API에는 새 모드를 공개하지 않는다.

완료 조건 테스트: TestDesignerSteerBoundary: 진행 중 호출 종료 뒤 나머지 tool 미실행·입력 한 번 / TestDesignerSteerTerminalRace: 먼저 수용된 지시를 늦은 reply가 덮지 않음 / TestDesignerSteerCompaction: 최신 Turn 보호와 다른 역할 무변경.

변경 허용 경로: `core/agent/types.go` · `core/agent/loop.go` · `core/agent/designer.go` · `core/agent/designer_steer_test.go` · `core/engine/designer.go` · `core/engine/designer_continue.go` · `core/engine/designer_delivery_test.go` · `core/store/design_delivery.go` · `core/store/design_reviews.go` · `docs/core/design/07-agent.md` · `docs/core/design/17-36-tool-batches.md`.

touches: `core/agent/types.go` · `core/agent/loop.go` · `core/agent/designer.go` · `core/engine/designer.go` · `core/engine/designer_continue.go` · `core/store/design_delivery.go` · `core/store/design_reviews.go` · `docs/core/design/07-agent.md` · `docs/core/design/17-36-tool-batches.md`. deps: `delivery-dispatch`.

brief — 왜: 진행 중 메시지를 다음 턴으로만 보내면 방향 수정이 늦어진다. 무엇을: 현재 작업 경계에서 새 지시를 우선 반영한다. 어떻게: 기존 run 종료와 continuation을 재사용한다.

### 6. choice-state

**`choice-state` — 결정 카드와 답변 소비를 원자적으로 저장한다** (production 약 240줄 추정) — 읽을 절: 이 설계 §5·§8, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-8.

typed decision 검증·질문 대기·답변 소비 transaction과 engine의 결과 소비를 준비한다. agent result의 선택 필드를 추가하되 reply schema·parseDesignReply의 외부 수용·역할 안내는 아직 활성화하지 않는다. 그래서 이 Task만 병합된 엔진은 답 UI가 없는 질문을 생성하지 않는다. 같은 카드의 중복 답, 일반 send 차단, 답 우선순위와 미전송 큐 유지, 삭제 확인과의 분리를 구현한다.

완료 조건 테스트: TestDesignChoiceAnswerOnce: 두 탭 경쟁·동일 request 재시도·stale/foreign 카드 / TestDesignChoiceBlocksSend: 일반 전송/수정/승격 차단, 취소/읽기 허용 / TestDesignChoicePriority: 답 먼저·기존 큐 유지·재open 뒤 질문 유지 / TestDesignerChoiceNoDraftAction: 질문 답이 등록/삭제 권한으로 변하지 않음.

변경 허용 경로: `core/store/design_choices.go` · `core/store/design_choices_test.go` · `core/store/design_delivery.go` · `core/store/design_reviews.go` · `core/store/design_chats.go` · `core/agent/maestro.go` · `core/agent/design_choice.go` · `core/agent/design_choice_test.go` · `core/engine/designer.go` · `core/engine/designer_packet.go` · `core/engine/designer_choice_test.go` · `docs/core/design/07-agent.md`.

touches: `core/store/design_choices.go` · `core/store/design_delivery.go` · `core/store/design_reviews.go` · `core/store/design_chats.go` · `core/agent/maestro.go` · `core/agent/design_choice.go` · `core/engine/designer.go` · `core/engine/designer_packet.go` · `docs/core/design/07-agent.md`. deps: `delivery-dispatch`.

brief — 왜: 질문을 출력하는 것만으로는 같은 대화의 다른 입력을 막을 수 없다. 무엇을: 질문 대기와 답 수용을 서버 상태로 만든다. 어떻게: 기존 turn과 source 연결을 원자적으로 갱신한다.

### 7. registration-order

**`registration-order` — 새 입력과 설계 등록의 순서를 보호한다** (production 약 240줄 추정) — 읽을 절: 이 설계 §6.2, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-11.

review/revise의 source_turn_id를 명시하고 review packet은 실제 모델에 전달한 사용자 입력·결정 답만 포함한다. 사용자 입력이 남아 있으면 이전 등록 제안/리뷰 PASS를 자동 등록으로 넘기지 않고 designer로 돌린다. registering_turn_id 잠금은 등록 본체 호출 전에 DB transaction으로 얻으며 늦은 send/stop은 기존 등록 우선 계약을 따른다. design_review의 경계 검사는 지시를 판단 prompt에 주입하지 않고 안전하게 종료하는 용도다. 기존 등록 오류·재시작 대조 규칙을 보존한다.

source-only 소비로 바꾸기 직전에 delivery-schema 이후 남은 NULL source old follow-up도 §4 백필을 완료한다. 출처가 확인되지 않는 행은 자동 등록하지 않는다.

완료 조건 테스트: TestDesignReviewSourceTransition: 두 Task 사이 생성된 old follow-up과 pending review/revise를 동일 출처로 이어 감 / TestDesignReviewInputOrder: 큐/질문 답/source 필터 정확성 / TestDesignReviewSteer: 리뷰에 지시 미주입, designer로 전달 / TestDesignRegisterInputRace: 입력 수용과 등록 시작의 단일 승자 / TestDesignRegisterAfterRestart: 등록 내용 대조·중복 외부 등록 없음.

변경 허용 경로: `core/store/design_reviews.go` · `core/store/design_reviews_test.go` · `core/store/design_delivery.go` · `core/engine/design_review.go` · `core/engine/design_review_register_test.go` · `core/engine/design_request_test.go` · `core/engine/designer.go` · `docs/design/register-review.md` · `docs/design/design-chat-flow.md` · `core/store/design_fields.go` · `core/store/design_fields_test.go`.

touches: `core/store/design_reviews.go` · `core/store/design_delivery.go` · `core/engine/design_review.go` · `core/engine/designer.go` · `docs/design/register-review.md` · `docs/design/design-chat-flow.md`. deps: `steer-boundary`, `choice-state`.

brief — 왜: 새 지시가 수용된 뒤 이전 초안이 등록되면 사용자 의도가 사라진다. 무엇을: 입력과 리뷰·등록 경합을 DB 경계로 정한다. 어떻게: 기존 PASS 뒤 등록 절차에 원자 admission 잠금을 잇는다.

### 8. chat-input-api

**`chat-input-api` — 채팅 입력과 큐·결정 답 API를 연결한다** (production 약 260줄 추정) — 읽을 절: 이 설계 §3~§6, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-9, 1-10.

기존 /design/send와 새 큐 수정/취소/승격·결정 답 route를 §4·§5대로 연결한다. Origin/content-type/크기·MIME·snapshot 검사, request_id와 version 충돌, readback·wake를 포함한다. model/effort/service_tier/context 선택 snapshot을 저장하고 explicit designer 선택에서 ServiceTier를 지우지 않게 한다. Fast는 catalog의 실제 tier id를 전달한다. 질문 생성 schema는 아직 비활성이고 질문 answer API가 먼저 준비된다. 기존 일반 send 클라이언트도 계속 작동한다.

현재 UI가 카드 표시/답변을 지원할 때만 보내는 accepts_choices를 입력 snapshot에 저장한다. 누락은 false이며 legacy send를 막지 않는다. 원 request_hash 판별은 최신 capability/default 해석보다 먼저 하고 수정된 snapshot은 비교 근거로 쓰지 않는다.

완료 조건 테스트: TestConsoleDesignOriginalRequestRetry: 큐 수정 뒤 원 POST 재시도·chat 0·첨부 변경 / TestConsoleDesignChoiceCapability: flag 누락/false/true 보존 / TestConsoleDesignQueueRetry: 동일 입력 재요청·first chat·동시 수정/승격 / TestConsoleDesignChoiceAnswer: source 검증·중복·선택/자유 입력·원문 보존 / TestConsoleDesignAttachmentOnly: 첨부만 허용·완전 빈 입력 거부·실패 원자성 / TestConsoleDesignQueueModelSnapshot: Fast/effort/첨부 고정과 실제 provider request 전달.

변경 허용 경로: `cmd/theora/console_design.go` · `cmd/theora/console_design_delivery.go` · `cmd/theora/console_design_choices.go` · `cmd/theora/console_design_delivery_test.go` · `cmd/theora/console_design_choices_test.go` · `cmd/theora/console_write.go` · `core/store/design_attachments.go` · `core/store/design_attachments_test.go` · `core/engine/designer.go` · `core/engine/designer_role_test.go` · `docs/core/design/17-11-console.md` · `docs/design/design-chat-ui.md`.

touches: `cmd/theora/console_design.go` · `cmd/theora/console_design_delivery.go` · `cmd/theora/console_design_choices.go` · `cmd/theora/console_write.go` · `core/store/design_attachments.go` · `core/engine/designer.go` · `docs/core/design/17-11-console.md` · `docs/design/design-chat-ui.md`. deps: `model-capabilities`, `registration-order`.

brief — 왜: 기존 HTTP는 pending 입력과 첨부만 입력을 거부하고 Fast 선택을 보존하지 않는다. 무엇을: 화면과 저장소가 같은 입력 계약을 쓴다. 어떻게: 기존 쓰기 보호와 snapshot 경계를 확장한다.

### 9. provider-stream

**`provider-stream` — 공급자 응답 조각을 요청별로 관측한다** (production 약 240줄 추정) — 읽을 절: 이 설계 §7.1, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-2.

Complete의 최종 반환 계약은 유지하고 JSON에 실리지 않는 request-local observer를 추가한다. Codex/xAI Responses text·tool argument 조각과 실제 HTTP attempt 시작/무효화를 정규화한다. nil observer는 기존 동작과 같고 shared Client에 가변 callback을 저장하지 않는다. Claude decode hook의 서명 변경이 필요하면 이 Task에서 compile 가능한 adapter까지 함께 바꾸되 다음 Task가 실제 Messages 이벤트를 맡는다. observer 오류는 provider 장애로 재시도하지 않는다.

완료 조건 테스트: TestStreamObserver: terminal 이전 두 fragment·event 없는 data.type·nil 동작 / TestStreamAttemptChanges: broken/overloaded/incomplete/cancel·account/model fallback 분리 / TestStreamObserverFailure: sink 오류 후 재시도와 tool 실행 없음.

변경 허용 경로: `core/codex/types.go` · `core/codex/client.go` · `core/codex/stream.go` · `core/codex/stream_progress.go` · `core/codex/stream_progress_test.go` · `core/codex/stream_retry_progress_test.go` · `core/codex/stream_test.go` · `core/codex/stream_retry_test.go` · `core/claude/decode.go` · `core/claude/options.go` · `cmd/theora/account_switch.go` · `cmd/theora/model_stream_test.go` · `docs/core/design/08-codex.md` · `docs/core/design/17-30-stream-retry.md`.

touches: `core/codex/types.go` · `core/codex/client.go` · `core/codex/stream.go` · `core/codex/stream_progress.go` · `docs/core/design/08-codex.md` · `docs/core/design/17-30-stream-retry.md`. deps: 없음.

brief — 왜: 완성 응답만 반환하는 경로가 화면까지의 실시간 전달을 막는다. 무엇을: 진행 중 public 조각을 관측할 수 있게 한다. 어떻게: 기존 SSE reader와 요청 객체에 선택적 observer를 더한다.

### 10. claude-stream

**`claude-stream` — Claude 응답 조각을 같은 계약으로 전달한다** (production 약 130줄 추정) — 읽을 절: 이 설계 §7.1, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-2.

Messages content block index별 text/input_json delta를 정규화하고 공통 retry 무효화 경계를 따른다. thinking/signature/redacted 블록은 observer에 보내지 않는다. 완성 Response와 사용량은 기존 decoder와 같다.

완료 조건 테스트: TestClaudeStreamObserver: interleaved blocks·terminal 전 text/argument·split unicode / TestClaudeStreamPrivateBlocks: reasoning/signature 없음·retry 첫 시도 무효화.

변경 허용 경로: `core/claude/decode.go` · `core/claude/stream_progress_test.go` · `core/claude/decode_test.go` · `core/claude/stream_retry_test.go` · `docs/core/design/16-phase2-first.md`.

touches: `core/claude/decode.go` · `docs/core/design/16-phase2-first.md`. deps: `provider-stream`.

brief — 왜: Claude의 조각도 현재 메모리에서만 합쳐진다. 무엇을: 동일한 채팅 스트림 동작을 Claude에서도 제공한다. 어떻게: 기존 Messages codec에 observer를 연결한다.

### 11. reply-prefix

**`reply-prefix` — 미완성 reply에서 공개 답변만 읽는다** (production 약 170줄 추정) — 읽을 절: 이 설계 §7.2, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-3.

reply 최상위 text JSON string의 안전한 prefix만 읽는 전용 parser와 테스트를 만든다. arbitrary key order·앞선 nested 값·부분 escape·UTF-8·surrogate pair·중복 키·손상 입력을 처리한다. raw args나 다른 tool 필드를 반환하지 않는다. 이 Task는 parser 단위이며 아직 live callback을 연결하지 않는다.

완료 조건 테스트: TestReplyPrefix: 한국어·여러 줄·따옴표·역슬래시·분할 유니코드·키 순서 / TestReplyPrefixRejects: nested text/중복 text/잘못된 JSON/상한에서 노출 없음.

변경 허용 경로: `core/agent/reply_prefix.go` · `core/agent/reply_prefix_test.go`.

touches: `core/agent/reply_prefix.go`. deps: 없음.

brief — 왜: 실제 답변은 reply 도구의 JSON 문자열 안에 있다. 무엇을: 미완성 도구 인자에서 공개 답만 안전하게 미리 본다. 어떻게: reply 전용 작은 prefix reader를 사용한다.

### 12. designer-stream

**`designer-stream` — 설계 응답 미리보기를 실행 기록에 남긴다** (production 약 250줄 추정) — 읽을 절: 이 설계 §7.1~§7.3, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-3.

일반 designer 요청에만 observer를 붙여 request/attempt/item 단위 note.design_stream을 기록한다. 첫 안전 조각은 즉시, 나머지는 100ms 또는 4KiB 묶음으로 flush한다. commentary와 reply preview를 구분하고 invalid reply·재시도·방향 변경·종료 때 reset한다. note는 context·사용량에서 제외하고 일반 로그의 가짜 tool 행으로 펼치지 않는다. Compaction과 다른 역할의 요청에는 observer가 없다. 저장 오류는 무시하지 않는다.

완료 조건 테스트: TestDesignStream: terminal 전 reply·정상 검증 뒤 확정 교체·병렬 대화 분리 / TestDesignStreamIsolation: compaction/다른 역할 비노출·request와 usage 무변경 / TestDesignStreamInvalidReply: draft_action/decision 검증 실패 시 preview 제거 / TestDesignStreamBatching: 조각별 DB 쓰기 금지·경계 flush·sink 실패.

변경 허용 경로: `core/agent/loop.go` · `core/agent/designer.go` · `core/agent/design_stream.go` · `core/agent/design_stream_test.go` · `core/agent/request_emit_test.go` · `core/agent/compaction_run_test.go` · `core/engine/designer_stream_test.go` · `core/engine/conversation_events_test.go` · `cmd/theora/console_log_summary.go` · `cmd/theora/console_log_test.go` · `docs/core/design/07-agent.md` · `docs/core/design/17-29-tool-log.md`.

touches: `core/agent/loop.go` · `core/agent/designer.go` · `core/agent/design_stream.go` · `cmd/theora/console_log_summary.go` · `docs/core/design/07-agent.md` · `docs/core/design/17-29-tool-log.md`. deps: `provider-stream`, `claude-stream`, `reply-prefix`, `steer-boundary`.

brief — 왜: 공급자 조각은 그대로 사용자 답변이 될 수 없다. 무엇을: 안전한 미확정 답변을 대화별로 추적한다. 어떻게: 기존 append-only note와 동기 Sink를 재사용한다.

### 13. chat-stream-feed

**`chat-stream-feed` — 대화별 실시간 응답을 SSE로 전달한다** (production 약 250줄 추정) — 읽을 절: 이 설계 §7.3~§7.4, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-4.

chat/turn/run 소유권을 검증하는 store 조회와 read-only SSE route를 만든다. events seq cursor, bounded batch, 초기 active projection, 재접속, terminal snapshot, ctx 취소와 write deadline을 처리한다. UI와 engine이 별도 프로세스여도 DB 기록으로 동작하며 raw request/response/credential/reasoning을 내보내지 않는다.

완료 조건 테스트: TestDesignStreamRead: DB 재open·다른 chat/run 거부·cursor와 bounded batch / TestConsoleDesignStream: final 이전 flush·Last-Event-ID·중복/단절/새 run·종료 정리.

변경 허용 경로: `core/store/design_stream.go` · `core/store/design_stream_test.go` · `cmd/theora/console_design_stream.go` · `cmd/theora/console_design_stream_test.go` · `cmd/theora/console_api.go` · `cmd/theora/ui.go` · `docs/core/design/17-11-console.md`.

touches: `core/store/design_stream.go` · `cmd/theora/console_design_stream.go` · `cmd/theora/console_api.go` · `cmd/theora/ui.go` · `docs/core/design/17-11-console.md`. deps: `designer-stream`.

brief — 왜: 기존 전역 SSE는 화면 변경 알림만 보낸다. 무엇을: 열린 대화에 실제 응답과 tool 상태를 전달한다. 어떻게: 기존 SQLite 기록과 SSE flush 패턴을 재사용한다.

### 14. chat-layout

**`chat-layout` — 승인한 채팅과 초안 패널 배치를 적용한다** (production 약 250줄 추정) — 읽을 절: 이 설계 §2·§9·§12, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-1.

기존 design.js의 연결된 입력 DOM·읽기 위치·초안 탭을 유지하며 승인한 중앙 채팅+초안만 적용한다. +/textarea/조건부 send의 같은 줄·여러 줄 하단 정렬, 밖의 좌우 도구 위치, 응답/초안의 여백과 typography를 맞춘다. 기존 완료 시간·소요·실제 모델·token/cache·마지막 완료 요청 context·누적 사용량과 오류/stop/등록 읽기 전용을 유지한다. CSS는 설계 화면에 한정하고 outer sidebar/다른 콘솔을 바꾸지 않는다. §12의 더미 수치/typing timer/예시 모델은 복사하지 않는다.

완료 조건 테스트: TestConsoleDesignComposerLayout: 빈 값/공백/첨부에 따른 send·+ 하단 정렬 wiring / TestConsoleDesignMetadata: 실제 완료 필드·미측정/창크기 미확인·누적 표시 / 기존 console_design_input/reading/first_send 검사 유지.

변경 허용 경로: `cmd/theora/console/design.js` · `cmd/theora/console/console.css` · `cmd/theora/console_design_compose_test.go` · `cmd/theora/console_design_controls_test.go` · `cmd/theora/console_design_reading_test.go` · `cmd/theora/console_design_input_test.go` · `cmd/theora/console_design_first_send_test.go` · `cmd/theora/console_design_metadata_test.go` · `docs/design/chat-compose.md` · `docs/design/design-chat-ui.md`.

touches: `cmd/theora/console/design.js` · `cmd/theora/console/console.css` · `docs/design/chat-compose.md` · `docs/design/design-chat-ui.md`. deps: `chat-input-api`, `chat-stream-feed`.

brief — 왜: 승인된 시각 시안이 운영 채팅에는 아직 없다. 무엇을: 채팅과 초안을 읽고 쓰기 편한 화면으로 만든다. 어떻게: 기존 편집 DOM과 metadata를 보존해 필요한 배치만 바꾼다.

### 15. chat-model-controls

**`chat-model-controls` — 모델 드롭다운과 추론 바·Fast를 연결한다** (production 약 230줄 추정) — 읽을 절: 이 설계 §2·§3, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-10.

오른쪽 Fast→모델→추론 순서를 구현한다. 모델 dropdown은 검색·스크롤·키보드 선택을 지원하고 chevron을 그리지 않는다. range는 모델 capability의 실제 순서/눈금/aria-valuetext를 사용한다. 미지원 Fast는 disabled 사유를 보이며 on/off는 추론을 바꾸지 않는다. 미확인 capability는 지원처럼 보이지 않는다. 선택은 전송 시 캡처되어 기존 큐에는 영향을 주지 않는다. 설정을 선택할 때 per-chat 전역 설정 파일을 쓰지 않는다.

완료 조건 테스트: TestConsoleDesignModelControls: 3/5/6 단계·상위 단계·미확인·unsupported Fast / TestConsoleDesignModelSnapshot: 선택 변경과 이미 큐에 저장한 모델 분리·실패 입력 유지.

변경 허용 경로: `cmd/theora/console/design.js` · `cmd/theora/console/console.css` · `cmd/theora/console_design_models_test.go` · `cmd/theora/console_design_controls_test.go`.

touches: `cmd/theora/console/design.js` · `cmd/theora/console/console.css`. deps: `chat-layout`, `model-capabilities`.

brief — 왜: 시안의 고정 모델 목록과 수치는 실제 지원을 뜻하지 않는다. 무엇을: 실제 capability로 선택기를 동작시킨다. 어떻게: 기존 settings/models API와 turn snapshot을 쓴다.

### 16. chat-stream-ui

**`chat-stream-ui` — 실시간 응답과 도구 상태를 대화에 그린다** (production 약 240줄 추정) — 읽을 절: 이 설계 §2·§7·§9, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-4.

대화 전용 EventSource를 연결해 provisional reply/commentary와 실제 tool call/result 상태를 부분 갱신한다. run/request/attempt/item/seq로 중복과 이전 응답을 막고 final snapshot으로 정확히 교체한다. 불완전 Markdown은 안전하게 표시하고 sanitizer 경계를 약화하지 않는다. 스트림 연결 실패·재접속·중지·이탈은 각각 표시/정리하며 textarea·포커스·IME·첨부·읽던 위치를 교체하지 않는다.

완료 조건 테스트: TestConsoleDesignStreamView: 두 조각·final 교체·retry reset·stale event·중복 없음 / TestConsoleDesignStreamReading: 스크롤/작성/첨부/화면 이탈 보존·동시 대화 분리.

변경 허용 경로: `cmd/theora/console/design.js` · `cmd/theora/console/console.css` · `cmd/theora/console_design_stream_ui_test.go` · `cmd/theora/console_design_reading_test.go` · `cmd/theora/console_design_input_test.go`.

touches: `cmd/theora/console/design.js` · `cmd/theora/console/console.css`. deps: `chat-layout`, `chat-stream-feed`.

brief — 왜: 진행 로그 갱신만으로는 답변이 생성 중 보이지 않는다. 무엇을: 도착하는 실제 응답을 읽을 수 있게 한다. 어떻게: 대화별 SSE projection만 해당 메시지 DOM에 적용한다.

### 17. chat-queue-ui

**`chat-queue-ui` — 대기 메시지와 지금 보내기를 대화에 표시한다** (production 약 240줄 추정) — 읽을 절: 이 설계 §2·§4·§6, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-5, 1-7, 1-9.

왼쪽 queue/steer 선택, accepted/queued/applying/applied 상태, 서버 확정 turn id·version을 연결한다. 큐 메시지는 transcript에 바로 표시하고 하단 작은 지금 보내기/수정/취소를 제공한다. request 재시도는 같은 id이며 실패·409에는 입력과 첨부를 보존한다. 수정은 기존 작성 초안을 덮지 않는다. Stop 뒤 큐 보존·자동 정지, reload 뒤 대기 상태를 server snapshot에서 읽는다. 반영됨은 새 run 첫 본 model_request 이후에만 쓴다.

완료 조건 테스트: TestConsoleDesignQueueView: 재전송·큐 수정/취소/승격·version 충돌·서버 상태 반영 / TestConsoleDesignSteerView: 대기/반영 구분·Stop 후 보존·기존 초안 덮기 금지.

변경 허용 경로: `cmd/theora/console/design.js` · `cmd/theora/console/console.css` · `cmd/theora/console_design_queue_ui_test.go` · `cmd/theora/console_design_first_send_test.go` · `cmd/theora/console_design_stop_test.go`.

touches: `cmd/theora/console/design.js` · `cmd/theora/console/console.css`. deps: `chat-layout`, `chat-input-api`.

brief — 왜: 진행 중 입력을 할 수 없고 큐의 처리 시점도 보이지 않는다. 무엇을: 사용자가 다음 메시지의 타이밍을 정한다. 어떻게: 서버의 delivery와 CAS API를 표시한다.

### 18. chat-choice-ui

**`chat-choice-ui` — 결정 카드 UI와 생성 계약을 함께 활성화한다** (production 약 280줄 추정) — 읽을 절: 이 설계 §2·§5·§9, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-8.

준비된 question validator/consumer/API에 연결하는 UI를 먼저 완성한 같은 Task에서 reply decision schema·parseDesignReply 수용과 designer 역할 안내를 활성화한다. 추천은 표시만 하고 선택/전송은 명시 동작이며 직접 입력은 항상 있다. pending 동안 main input/첨부/큐 수정·승격을 막고 취소/읽기/모델 설정은 허용한다. 답 수용 뒤 원래 작성 초안을 유지해 재개하고 동일 카드 중복 답은 서버 상태로 수렴한다. 등록/삭제 권한은 이 카드가 만들지 않는다.

입력별 accepts_choices가 true일 때만 decision schema와 결과 수용을 켠다. specTools(Spec)→toolSpecs→designerSchemas 호출부까지 연결하여 다른 역할과 false 기본 schema를 유지한다. false인 옛 UI/옛 탭/옛 큐는 기존 reply 계약이며 임의 decision은 거부한다. 새 UI는 카드 렌더러/답 endpoint가 있는 이 판본에서만 flag를 전송한다. engine/UI 동시 배포를 가정하지 않는다. capability는 재시작과 내부 revise source를 따라 유지하고 reviewer 질문 생성에는 쓰지 않는다.

완료 조건 테스트: TestDesignerChoiceOldClient: old/new API·old tab·queued restart의 질문 허용 차이와 false 결과 거부 / TestConsoleDesignChoiceClient: 새 page만 capability를 보내고 old send는 409 카드 안내 또는 기존 정상 동작 / TestDesignerChoicePayload: valid/invalid schema·추천·중복 option·draft_action 배타 / TestConsoleDesignChoiceView: 선택/자유 입력·잠금/해제·두 번째 카드·중복 답·초안 보존 / TestDesignerChoiceAnswerContext: source/선택 원문·continuation/compaction·다른 chat 계속.

변경 허용 경로: `core/agent/designer.go` · `core/agent/designer_choice_test.go` · `core/engine/designer_choice_test.go` · `cmd/theora/console/design.js` · `cmd/theora/console/console.css` · `cmd/theora/console_design_choice_ui_test.go` · `roles/designer/agent.md` · `docs/core/design/07-agent.md` · `docs/core/design/12-roles.md` · `core/agent/types.go` · `core/engine/designer.go` · `cmd/theora/console_design_choices_test.go` · `core/agent/maestro.go` · `core/agent/schema.go` · `core/agent/designer_test.go` · `core/agent/skills_test.go` · `core/agent/maestro_test.go`.

touches: `core/agent/designer.go` · `cmd/theora/console/design.js` · `cmd/theora/console/console.css` · `roles/designer/agent.md` · `docs/core/design/07-agent.md` · `docs/core/design/12-roles.md` · `core/agent/types.go` · `core/engine/designer.go` · `core/agent/maestro.go` · `core/agent/schema.go`. deps: `chat-layout`, `chat-queue-ui`, `choice-state`, `chat-input-api`.

brief — 왜: 결정을 기다리는 동안 다른 응답이 이어지면 질문의 의미가 흐려진다. 무엇을: 카드 답을 대화의 명확한 진행 경계로 만든다. 어떻게: 서버 대기 상태와 UI를 같은 활성화 변경으로 잇는다.

### 19. chat-experience-checks

**`chat-experience-checks` — 합의한 채팅 흐름을 연결해서 검증한다** (production 약 80줄 추정) — 읽을 절: 이 설계 §9, DESIGN §3 및 아래 규칙의 절. 부족한 것: 1-12.

실제 embedded JS/CSS와 isolated HTTP/SSE fixture를 통한 통합 시나리오를 검증한다. 정적 문자열 검사는 보조일 뿐 최종 증거가 아니다. desktop/narrow·light/dark 화면, 실제 스트리밍 지연 경계, 끼어들기/큐/질문/stop/재접속/등록 경합을 확인한다. 재현된 작은 결함은 해당 변경 파일 안에서 고치고 focused 회귀를 추가한다. 별도 브라우저 설치/새 dependency/운영 데이터 사용은 하지 않는다. 브라우저 또는 OS 한글 IME를 실행할 수 없으면 ask_user로 운영자 검증을 요청하고 실제 확인과 미확인을 구분한 evidence를 남긴다. 실행하지 않은 화면/IME/provider smoke를 PASS로 쓰지 않는다.

완료 조건 테스트: TestDesignChatFlow: 실제 HTTP 경로의 queue→steer→choice→answer→final와 재open / TestDesignChatStreamFlow: terminal을 막은 fixture에서 partial 도착·중복 없는 교체 / §9 browser matrix 원문과 스크린샷, 검증 불가능 항목의 명시.

변경 허용 경로: `cmd/theora/console_design_experience_test.go` · `cmd/theora/console_design_stream_test.go` · `cmd/theora/console_design_delivery_test.go` · `cmd/theora/console_design_choices_test.go` · `cmd/theora/console/design.js` · `cmd/theora/console/console.css` · `core/engine/designer_experience_test.go` · `core/store/design_delivery_test.go` · `core/store/design_choices_test.go` · `docs/core/acceptance/chat-experience-evidence.md`.

touches: `cmd/theora/console_design_experience_test.go` · `core/engine/designer_experience_test.go` · `docs/core/acceptance/chat-experience-evidence.md`. deps: `chat-model-controls`, `chat-stream-ui`, `chat-queue-ui`, `chat-choice-ui`.

brief — 왜: 개별 기능 PASS만으로는 서로 얽힌 대화 상태의 결과를 보장하지 못한다. 무엇을: 승인한 경험의 실제 연결 동작을 확인한다. 어떻게: 격리 fixture와 실제 브라우저 증거를 합친다.

## 12. 승인한 시안의 동결 참조

시안 원본은 `.theora/drafts/chat-experience-research/2026-10-15-chat-prototype/01-chat/screens/index.html`이며 SHA-256 `f70e4b280635cbaa9ff35037e984b3db0341796998c4180036533c0286f6252b`다. 원본과 스크린샷은 운영자가 보존한다. 아래에는 필요한 시각 수치와 배치를 발췌했으므로 Task worktree가 금지된 `.theora/`를 읽거나 별도 Site에 접근할 필요가 없다. 동작 정본은 §2–9다. 시안의 outer sidebar/study bar, 예시 모델·토큰·응답, typing timer와 mock submit은 production에 넣지 않는다.

### 12.1 배치

- 채팅 본문은 읽기 폭을 제한하고 초안은 오른쪽에서 설계/Task/JSON을 전환한다. 좁은 화면은 초안을 접거나 별도 표시하며 입력과 가로 스크롤을 침범하지 않는다. 바깥 콘솔은 현재 것을 유지한다.
- 입력 테두리 안은 왼쪽 +, 가운데 늘어나는 textarea, 오른쪽 조건부 보내기다. 한 줄은 같은 높이, 여러 줄은 두 버튼이 textarea 아래 가장자리에 맞는다.
- 테두리 밖 왼쪽은 다음에 보내기/지금 끼어들기, 오른쪽은 Fast 번개/모델 검색 dropdown/모델별 추론 바다. 모델 이름 옆 chevron은 없다.
- 결정 카드는 제목·설명 아래 추천 배지와 선택지, 항상 가능한 직접 입력, 명시적 선택 보내기를 가진다. 추천을 미리 확정하지 않는다. 전송 후 결정 결과가 카드와 대화에 남는다.
- 대기 입력은 user bubble로 표시하며 아래에 작은 대기 중/지금 보내기/수정/취소가 붙는다. 진행/반영/완료를 구분한다.
- 응답 아래 완료 시각·소요·실제 모델과 token/cache/context를 작은 중립색 글씨로 표시한다. 헤더는 대화 누적 사용량이다. 미측정 정보를 만들지 않는다.

### 12.2 시안 스타일 발췌

원본 CSS에서 해당 selector의 최종 선언을 추출한 참고다. 선택된 selector만 담았으므로 독립 실행용 stylesheet가 아니다. 기존 Theora 테마 변수와 설계 화면 범위에 맞춰 적용하며 dark theme·포커스·상태는 §2·§9 검증이 정본이다. 스타일 발췌가 다른 운영 화면에 전역 적용되는 일은 없어야 한다.

```css
:root{font-family:Inter,"Segoe UI","Malgun Gothic",sans-serif;color:#292b29;background:#e8e9e5;font-synthesis:none;--paper:#fcfcfa;--surface:#f2f3ef;--line:#dfe2da;--muted:#696f65;--green:#345c43;--tint:#eaf0e7;--ink:#292b29}
.conversation{flex:1;min-width:0;display:flex;flex-direction:column;position:relative}
.scroll{overflow:auto;flex:1;scrollbar-width:thin;scrollbar-color:#d5dbcf transparent;scroll-behavior:auto}
.messages{max-width:772px;margin:auto;padding:34px 38px 25px;font-size:14px;line-height:1.85}
.user-message{margin:0 0 31px auto;width:fit-content;max-width:88%;padding:13px 18px;border-radius:16px 16px 4px 16px;background:#edf0e8;line-height:1.8;white-space:pre-wrap;overflow-wrap:anywhere}
.assistant-message{margin-bottom:28px}
.assistant-message h2{font-size:18px;line-height:1.5;letter-spacing:-.5px;font-weight:550;margin:2px 0 13px}
.question{border:1px solid #dbe2d3;border-radius:12px;background:#fff;margin:20px 0 16px;overflow:hidden}
.option{border:1px solid transparent;border-radius:8px;background:#f7f9f4;display:flex;gap:11px;padding:12px;text-align:left;align-items:flex-start}
.option[aria-checked=true]{border-color:#6b8756;background:#eef4e7}
.composer-area{flex:none;width:100%;max-width:772px;margin:0 auto;padding:0 32px 17px;background:var(--paper)}
.compose{border:1px solid #ccd5c2;border-radius:16px;background:#fff;box-shadow:0 3px 12px #27391d07;padding:10px 11px;display:flex;align-items:flex-end;gap:10px}
.compose textarea{width:auto;border:0;resize:none;outline:none!important;background:transparent;color:#283823;min-height:28px;max-height:140px;padding:1px 0;font-size:13px;line-height:26px;flex:1;min-width:0}
.composer-tools{display:flex;align-items:center;gap:8px;position:relative;flex-wrap:wrap;margin:9px 3px 0;margin-top:8px}
.inspector{width:305px;flex:none;border-left:1px solid var(--line);background:#f6f7f2;padding:23px 23px;overflow:auto}
.draft-title{font-size:19px;line-height:1.5;letter-spacing:-.7px;margin:8px 0 10px;font-weight:550}
.panel-tabs{display:flex;gap:15px;border-bottom:1px solid #dce2d4;margin:19px 0}
.panel-tabs button{padding:0 0 9px;border:0;border-bottom:2px solid transparent;background:transparent;font-size:11px;color:#819074}
.task-row{display:flex;gap:9px;margin:16px 0;font-size:11px;line-height:1.8;color:#56694a}
@media(min-width:1500px){.messages{padding-top:42px}}
@media(min-width:1500px){.inspector{width:330px;padding:26px}}
@media(max-width:1100px){.messages{padding:28px}}
@media(max-width:1100px){.composer-area{padding:0 23px 15px}}
@media(max-width:1100px){.inspector{width:265px;padding:20px 18px}}
@media(max-width:800px){.messages{padding:27px 22px}}
@media(max-width:800px){.composer-area{padding:0 18px 13px}}
@media(max-width:800px){.user-message{max-width:94%}}
.model-option{display:flex;align-items:center;width:100%;gap:10px;padding:9px 11px;border:0;border-radius:7px;background:transparent;text-align:left}
.compose[data-locked=true] textarea{color:#8b9380;min-height:28px;flex:1;min-width:0;width:auto;padding:1px 0;line-height:26px}
@media(max-width:800px){.question{margin-top:12px}}
@media(max-width:800px){.composer-tools{gap:4px;column-gap:3px;row-gap:8px;margin:8px 1px 0}}
.model-search{width:100%;padding:9px 11px;border:1px solid #e0e5d9;background:#f6f8f2;border-radius:7px;font-size:12px;margin-bottom:7px}
.model-options{max-height:290px;overflow:auto;scrollbar-width:thin}
.effort-control{display:flex;flex-direction:column;width:105px;flex:none;padding:0 7px;margin-left:5px;border-left:1px solid #e2e8db}
.effort-range{accent-color:#617d4b;width:100%;height:15px;margin:0;cursor:pointer}
.fast-icon{display:grid;place-items:center;width:28px;height:28px;flex:none;border:1px solid transparent;background:transparent;border-radius:7px;color:#929a87;margin-left:2px}
.fast-icon[aria-pressed=true]{background:#e7efdc;color:#567a34;border-color:#d4dfc6}
@media(max-width:800px){.effort-control{width:91px;padding:0 5px;margin-left:2px}}
@media(max-width:800px){.fast-icon{width:25px;height:26px;margin:0}}
@media(max-width:800px){.model-options{max-height:260px}}
@media(max-width:800px){.model-option{padding:8px 9px}}
.compose>.icon-button{width:28px;height:28px;color:#78866c;flex:none}
.compose>.send{flex:none;width:29px;height:29px;align-self:flex-end;margin-bottom:0}
.model-settings{position:relative;margin-left:auto;display:flex;gap:6px;align-items:center;min-width:0;order:2}
.composer-tools>.mode-switch:not([hidden]){order:0;flex:0 0 auto;margin:0}
.composer-tools>.tools-spacer{order:1;flex:1}
.model-settings .model-popover{left:auto;right:0;bottom:39px}
.model-settings .model-chip{max-width:165px;padding:5px 6px}
.model-settings .effort-control{width:112px}
.queued-item{display:flex;flex-direction:column;align-items:flex-end;margin:0 0 24px}
.queued-bubble{margin:0 0 5px;max-width:88%;border:1px solid #dfe5d6;background:#f1f4eb}
.queued-actions{display:flex;align-items:center;gap:10px;padding:0 5px;font-size:10px;color:#8a937f}
.queued-actions button{padding:3px 0;background:transparent;border:0;color:#738363;font-size:10px}
@media(max-width:800px){.compose{gap:7px;padding:9px 10px}}
@media(max-width:800px){.model-settings{gap:3px;flex:0 0 auto;margin-left:auto}}
@media(max-width:800px){.model-settings .model-chip{max-width:118px;flex:0 1 auto}}
@media(max-width:800px){.model-settings .effort-control{width:100px;margin-left:3px}}
@media(max-width:800px){.composer-tools>.mode-switch:not([hidden]){order:0;flex:0 0 auto;max-width:100%;margin:0}}
@media(max-width:800px){.composer-tools>.tools-spacer{display:none}}
@media(max-width:800px){.model-settings .model-popover{max-width:calc(100vw - 40px)}}
@media(max-width:800px){.queued-actions{gap:9px}}
.chat-stats{font-size:10px;color:#87937c;line-height:1.7;margin-top:5px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.response-meta{display:block;font-size:11px;line-height:1.8;color:#819073;margin-top:15px}
@media(max-width:800px){.chat-stats{font-size:9px}}
@media(max-width:800px){.response-meta{font-size:10px;line-height:1.8}}
```
