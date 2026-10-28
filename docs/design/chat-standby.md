# 관리 작업과 무관하게 채팅 응답을 시작한다 (chat-standby)

## 0. 결과

**사용자의 처음 요청.** 채팅 한 번을 보낸 뒤 ‘시작하는 중’에서 2분 넘게 기다렸다. 사용자는 태스크·서브에이전트가 채팅과 자리를 공유하는지 물었고, 공통 엔진 순서에서 태스크 캐시·문서 관리가 채팅 시작보다 먼저라는 설명 뒤 다음과 같이 요청했다: “채팅은 항상 스탠바이 상태였으면 좋겠어. 다른 처리들을 뒤에서 몰래 하더라도, 일단 대답부터 시작해야 된다는 소리야.”

**관찰.** chat 132 / turn 814는 2026-10-29 01:00:25 KST 수용, run 15815는 01:02:51 시작, 첫 model_request는 01:02:55, 첫 실제 commentary는 01:02:59, 답 완료는 01:03:32였다. 호출 전 146초 지연은 확인했지만 당시 어느 함수가 그 시간을 썼는지는 확정하지 않았다. 따라서 특정 캐시 함수가 146초 걸렸다고 전제하지 않는다.

**결과.** 엔진 초기화가 끝난 뒤에는 ready 채팅 입력·해당 대화의 완료·정지 신호를 독립적으로 처리한다. 태스크 캐시 관리, 문서 발행, 로컬 main 따라가기, 태스크 ready 계산·시작 등 공통 관리 작업이 이미 진행 중이어도 새 채팅의 실제 provider 요청을 시작할 수 있다. ‘접수했습니다’ 같은 고정 답이나 UI 표시만 먼저 내는 것으로 완료를 대신하지 않는다. 다른 대화 간 동시 실행, 같은 대화의 하나씩 실행·queued·steer·정지·삭제·미완료 턴 이어가기 및 엔진 교체는 기존 저장 계약을 유지한다.

**범위.** 코드 원인은 채팅 실행·중지·완료 수거가 태스크 관리와 같은 scheduler 순회 및 e.mu 소유권에 묶인 데 있다. 단순 함수 순서 변경은 이미 관리 작업 중에 도착한 메시지를 풀지 못하므로 해결이 아니다. 별도 프로세스·설정·의존성·가짜 응답·전역 에이전트 풀을 추가하지 않는다. 실제 모델 응답 속도, 채팅 자체의 필수 문맥·MCP 준비 및 사용자가 요청한 도구 실행의 소요시간을 일정 시간 이내로 보장하는 변경은 아니다. 인증·권한·지출 검사를 우회하지 않는다.

## 1. 부족한 것과 원인

1. `Engine.Run`은 wake 뒤 `Tick` 하나를 마쳐야 다음 입력을 본다. `Tick`이 e.mu 아래 완료 수거·자산 게시를 하고, `schedule`이 태스크 캐시·문서·재빌드를 확인한 다음 `admit`의 ready 계산 뒤 designer를 시작한다. 태스크 자리를 쓰지 않아도 채팅은 그 직렬 경로에 붙어 있다.
2. `e.designers` 생성·중지·완료 수거와 `backgroundWorkers`·교체 대기 조회·종료가 지금 e.mu 소유권을 가정한다. 시작만 별도 goroutine으로 옮기면 중복 claim, map 경합, 종료 뒤 쓰기 또는 교체 누락을 만들 수 있다. 이 동일 소유권 원인을 생성·수거·중지·조회·종료 전체에서 함께 고쳐야 한다.
3. 현재 대화 동시 실행 검사는 다른 대화가 같이 도는 것을 보지만, 관리 작업이 이미 멈춘 상태에서 그 뒤 도착한 입력의 첫 실제 provider 요청이 시작되는지는 보장하지 않는다.

## 2. 변경 방식

- 기존 엔진 수명 안에서 채팅의 wake·소유권을 태스크 관리 경로와 분리한다. 저장된 입력과 현재의 claim/CAS를 정본으로 쓰고 새 영속 큐나 주기 polling은 만들지 않는다. 입력·완료·중지·설정 신호가 관리 순회의 대기와 독립적으로 채팅 처리를 깨우며, 어느 쪽도 상대 쪽 wake를 소비하지 않는다. 같은 신호 중복은 합쳐도 저장된 입력은 잃지 않는다.
- 채팅 실행 소유자는 한 곳이다. 대화별 job 등록·완료 수거·중지와 lifecycle 조회가 그 소유권 아래 일관된 값을 본다. 채팅 시작·완료에 e.mu나 태스크 관리 worker 완료를 기다리는 의존을 남기지 않는다. cold reset 전에는 새 턴을 시작하지 않고, 정지·재시작 때 채팅 처리 루프와 작업·캐시 worker의 cancel·join 및 마지막 결과 수거가 store 종료 전에 끝나야 한다. 교체 중 채팅 시작과 이어가기는 §20.3을 따른다.
- 채팅은 태스크 실행 슬롯을 쓰지 않는다. 정상 채팅 모델이 있는 입력의 시작을 태스크 병렬 상한이나 구현자·조율자 설정만으로 막지 않는다. 실제 채팅 모델의 인증·provider 오류·권한은 기존 요청 경계에서 처리한다. 다른 작업의 공급자 장애 대기를 그대로 적용해 채팅을 막는 경로가 있다면 채팅 자신의 모델·요청 경계에 맞게 분리하고, 태스크 쪽 장애 정책은 유지한다.
- 기존 설정 snapshot, 저장된 model 선택, request-id/CAS, 같은 대화의 순서와 승인 정책을 유지한다. 에러는 기존 engine 종료·기록 규칙에 연결해 버리지 않는다. 새로운 goroutine 소유자는 DESIGN §3.2에 반영하고, §4.5·§15.3·§20.3의 소유권·wake·종료 설명을 실제 코드와 함께 고친다. §8.6의 전역 backoff·인증 대기 설명도 Task admission에 적용되는 정책과 채팅 자신의 snapshot·요청 경계로 구분해 같은 Task에서 고친다.

## 3. Task

width: tasks 1 chain 1 start 1 review-deps 0

### chat-dispatch — 관리 처리 중에도 채팅의 실제 응답 요청을 시작한다

production 약 300줄 규모의 한 원인 수정으로 한다. 서로 떼면 map 소유권·종료가 깨지는 변경이므로 원자적으로 착륙한다. 읽을 것: 이 설계 전체, DESIGN §3.2·§3.3·§4.5·§8.6·§15.2·§15.3·§15.4·§20.1·§20.3, IMPLEMENTER-BRIEF. Gaps: 1, 2, 3. 전체 검사는 gate가 한다.

**완료 조건 테스트.** 새 외부 약속을 `TestChatStandby`라는 계약 하나로 `docs/core/TESTS.md`에 등록하고 같은 이름의 top-level 테스트 하나로 검증한다. 실제 `Engine.Run`의 관리 순회가 대역의 차단 가능한 작업에 진입한 것을 channel로 확인하고, 그 뒤 store 입력 수용 및 실제 wake 경로로 새 채팅을 넣는다. 관리 작업을 풀지 않은 채 채팅의 첫 provider 요청이 관찰되어야 한다. 이 검사는 단순 순서 변경으로는 통과할 수 없어야 하며, 임의 sleep·운영 provider·운영 DB를 쓰지 않는다. 같은 계약의 표에서 공통 관리가 막힌 상태의 채팅 정지, 중복 wake에도 같은 턴의 중복 실행 없음, 태스크 슬롯 0에서도 채팅 시작, 엔진 취소 뒤 루프·job 합류를 검증한다. 별도 대화 동시 실행·순서·캐시·교체는 기존 `TestDesignConversation`, `TestRestart`·관련 기존 검사를 사용해 바뀐 소유권 회귀를 확인한다. 실제로 채팅과 무관한 필수 태스크 역할 미설정 또는 타 provider backoff 때문에 ready 입력을 막는 코드를 바꾼다면 같은 계약 표에서 그 경계를 검증한다. 테스트를 먼저 실행해 기존 구조에서 의도한 차단으로 실패함을 확인하고, 이를 fake 실패나 초기화 실패와 구분해 증거를 남긴다.

**필수 검사 argv.** `checks`는 빈 배열로 둔다. 새 테스트는 아직 존재하지 않으므로 등록 전 현재 main에서 실행할 수 있다는 조건을 충족하는 필수 argv로 포장하지 않는다. 구현자는 새 회귀 검사와 영향 범위 검사를 직접 실행하고 엔진 후보 gate가 전체 필수 검사를 수행한다. 독립 리뷰는 gate 원문과 실제 테스트·TESTS 계약을 확인한다.

**allowed:** `core/engine/`, `core/policy/`, `docs/core/design/03-budgets.md`, `docs/core/design/04-execution.md`, `docs/core/design/08-providers.md`, `docs/core/design/15-engine.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. engine은 designer 소유권을 읽는 기존 형제 파일 전체가 원인 수정 범위라 디렉터리를 허용한다. policy는 DESIGN의 goroutine 소유자 허용 목록과 짝인 기계 검사가 실제로 바뀌어야 하는 경우에만 수정한다. 그 밖의 필요한 경로는 이유를 `record_decision`에 기록하고 계속한다.

**touches:** `core/engine/scheduler.go`, `core/engine/wake.go`, `core/engine/types.go`, `core/engine/designer.go`, `core/engine/designer_stop.go`, `core/engine/provider.go`, `core/engine/rebuild.go`, `docs/core/design/03-budgets.md`, `docs/core/design/04-execution.md`, `docs/core/design/08-providers.md`, `docs/core/design/15-engine.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. 새 chat 처리 파일과 검사 파일은 구현자가 실제 위치를 정하고 결정에 남긴다. deps: none.

## 4. 확인과 적용

엔진의 후보 gate와 독립 리뷰 PASS 뒤 엔진만 main에 병합한다. 직접 main commit·push·병합, 운영 DB 직접 수정, 다른 진행 중 Task 중단은 하지 않는다. Goal 완료에 따른 정상 자식 바이너리 교체 뒤 실제 채팅의 입력 수용·run 시작·첫 model_request 시각과 적용된 binary revision을 확인한다. 운영에서 일부러 다른 작업을 멈추거나 테스트 메시지를 전송하지 않는다. 실제 관찰 기회가 없으면 자동 검사와 구분해 미확인으로 보고한다. 기존 146초 지연을 정확히 재현했다고 주장하지 않는다.
