# 콘솔 등록이 대화에 등록 안내를 남긴다 (design-register-notice)

받은편지함·초안 칸의 등록 버튼으로 Goal을 등록하면, PASS 리뷰 턴의 안내가 "등록 준비"에서 "Goal을 등록했습니다"로 바뀐다. 안내는 화면 표시용이라 설계자 문맥에 들어가지 않는다.

## 0. 결과

사용자 요청(2026-10-22, 대화 30에서 받은편지함 카드로 notify-human-only를 등록한 뒤):

- "채팅에는 골을 등록했다는 문구가 전혀 없어. 컨텍스트에는 포함되지 않지만 골을 등록했다고 표시해주는 장치가 필요하겠어."

결과:

- 콘솔 `/design/register`로 등록하면, 등록한 판본의 PASS 리뷰 턴 안내가 `Goal <id>를 등록했습니다. [Goal 확인](/projects).`로 바뀐다. 대화 등록(register 출처)이 남기는 성공 안내와 같은 문구다.
- 이 문구는 턴의 `notice`(표시 전용 안내)에만 쓴다. 설계자·리뷰어 packet은 `notice`를 싣지 않으므로 모델 문맥은 바뀌지 않는다.
- Goal 쓰기·초안 연결과 같은 transaction이다. 등록이 거부·rollback되면 안내도 바뀌지 않는다.

확인 방법: TestDesignDrafts가 콘솔 등록 뒤 PASS 턴의 notice가 위 문구인지 확인한다. 착륙 뒤 운영 관찰(운영자): 다음 받은편지함 등록 뒤 대화 마지막 PASS 턴에 등록 문구가 보인다.

## 1. 부족한 것

1. `RegisterReadyDesign`(core/store/design_ready.go:72)은 Goal·초안 연결만 쓰고 대화 턴을 건드리지 않는다. 그래서 PASS 턴에 `r<n>은 등록 준비가 됐습니다. 등록 요청 전에는 등록하지 않습니다.`(core/engine/design_review.go:520)가 등록 뒤에도 남는다. 대화 30 턴 205에서 확인했다.
2. DESIGN §20.6의 콘솔 등록 문단(docs/core/design/20-design-chat.md:132)이 이 안내 갱신을 적지 않는다.

## 2. 설계

- `RegisterReadyDesign`은 `registerDesignDraft` 성공 뒤 같은 transaction에서 `design_turns`의 `chat_id=? AND kind='review' AND run_id=<ready[0].PassRun>` 행의 `notice`를 위 문구로 바꾼다. 새 턴·새 kind·새 열을 만들지 않는다.
- 미읽음 트리거는 notice가 빈 값에서 바뀔 때만 켜지므로, 이미 안내가 있던 PASS 턴은 미읽음이 되지 않는다. 그대로 둔다.
- issue 동기화 warning은 지금처럼 응답 toast로만 돌려준다.

## 3. 하지 않는 것

- 대화 끝에 별도 표시 턴을 더하지 않는다. PASS 뒤 대화가 이어졌다면 안내는 그 PASS 턴 자리에 보인다.
- 엔진 register 경로의 안내는 바꾸지 않는다.

## 4. Task

### register-notice

부족한 것 1·2. 변경 허용 경로: `core/store/design_ready.go`, `core/store/contract_design_drafts_test.go`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`(DesignDrafts 계약 문장). 읽을 절: DESIGN §20.6, §5.1(design_turns). 완료 조건: TestDesignDrafts의 콘솔 등록 검사가 PASS 턴 notice 문구를 확인한다. 전체 검사는 gate가 한다.
