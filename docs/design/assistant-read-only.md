# 비서 화면이 스스로 다시 읽는 반복을 없앤다 (assistant-read-only)

비서 화면은 열려 있는 동안 변화가 없어도 대화와 설정을 약 1.5초마다 다시 읽는다. 원인은 비서 대화를 찾는 GET이 매번 DB에 쓰기를 남겨 스스로 "대화 표가 바뀌었다" 알림을 만들기 때문이다. 이 반복이 서버를 바쁘게 해서 비서 화면 첫 표시가 3.0초로 늦고, 열려 있는 동안 다른 설정 읽기도 느려진다.

이 파일이 이 Goal의 설계 정본이다. 설계·비서 방별 모델 저장(설정 다시 읽기 제거)과 보드 snapshot 크기는 이 Goal에서 다루지 않는다.

## 0. 결과

사용자 관찰(2026-10-19): 설계와 비서 페이지만 처음에 시간이 길게 걸린다.

측정(2026-10-19, 운영 UI 7470, 브라우저 resource timing, 엔진 running):
- Task 보드: 표 행 표시 0.8 s. 설계: 레이아웃 1.6 s. 비서: 레이아웃 3.0 s.
- 비서 화면이 열려 있으면 `/api/assistant` + `/api/settings` 쌍이 약 1.5 s 간격으로 계속 반복되고, `/api/settings`의 서버 시간이 1.5~3 s다. 화면을 닫으면 같은 요청이 5 ms다. 반복 중에는 밖에서 보낸 `/api/settings`도 1.0~2.7 s로 느려진다.
- 원인 확인: 화면 없이 `GET /api/assistant` 한 번만 보내도 `/events`에 `tables: ["design_chats"]`가 하나 온다. `core/store/assistant.go` `assistantChat`이 조회 때마다 `UPDATE design_chats SET id=id WHERE kind='assistant'`로 쓰기 잠금을 잡기 때문이다. 비서 화면은 `design_chats` 변경에 화면을 다시 읽으므로(`console.js` `panelTables.design`) GET → 쓰기 → 변경 알림 → GET이 끝없이 돈다.

결과(착륙 뒤 참이어야 하는 것):
1. 비서 대화가 이미 있으면 그 대화를 찾는 일(`AssistantChat`)은 DB에 쓰지 않으며 변경 알림을 만들지 않는다. 대화가 없을 때만 지금처럼 쓰기 잠금 안에서 확인 후 만든다(엔진·UI 연결 사이 중복 생성 방지 유지). 비서 대화는 지우지 않으므로(§5 `design_chats.kind`) 있는 대화의 id는 바뀌지 않는다.
2. 비서 화면을 열어 두고 아무 변화가 없으면 `/api/assistant`를 다시 요청하지 않는다(처음 대화를 만드는 진입은 생성 알림으로 한 번 더 읽을 수 있다).
3. 그 밖의 화면·API 응답 모양·엔진 동작은 바꾸지 않는다.

자동 검사: 결과 1은 store 계약 테스트가 확인한다(§3). 결과 2는 결과 1과 기존 `panelTables.design` 처리의 귀결이며 화면 테스트 fixture는 실제 commit 알림을 받지 않으므로 운영 측정으로 확인한다.

확인: 착륙·재빌드 뒤 세션이 같은 resource timing 측정으로 비서 화면 진입을 재고 결과를 `.theora/evidence/assistant-read-only/`에 남긴다. 기대: 비서 레이아웃이 설계와 같은 수준(base 도착 + 1초 안), 진입 뒤 10초 동안 변화가 없으면 `/api/assistant` 추가 요청 0.

## 1. 부족한 것

- 1-1 `core/store/assistant.go` `assistantChat`이 기존 대화 조회에도 쓰기(`UPDATE … SET id=id`)를 한다. `AssistantChat`(콘솔 GET·Telegram 입력)과 `AcceptAssistantTelegram`이 이 함수를 쓴다.
- 1-2 문서가 이 규칙을 적지 않는다: `docs/core/design/05-storage.md`의 `design_chats.kind` 줄.

## 2. 변경

- `AssistantChat`은 먼저 쓰기 없이 `kind='assistant'` 첫 대화를 읽고, 있으면 그 id를 돌려준다. 없을 때만 지금의 쓰기 트랜잭션(잠금 → 재확인 → INSERT)을 탄다. `AcceptAssistantTelegram`처럼 이미 쓰기 트랜잭션 안에서 부르는 곳은 그대로 둔다.
- 문서: §5 `design_chats.kind` 줄에 "있는 비서 대화 조회는 쓰지 않고, 없을 때만 쓰기 잠금 안에서 만든다. 조회 쓰기는 변경 알림을 만들어 화면 갱신을 되부른다"를 적는다.

## 3. 하지 않는 것

- `console.js`의 `tables` 신호 처리, `design.js`의 설정 읽기, 보드 snapshot·`/api/settings` 응답 내용은 바꾸지 않는다.
- 검사: `docs/core/TESTS.md`의 core/store 목록에 `AssistantChatLookup — 있는 비서 대화 조회는 commit하지 않아 변경 신호를 만들지 않고, 없을 때만 쓰기 잠금 안에서 하나만 만든다. — DESIGN §5·§18.3`을 더하고 `TestAssistantChatLookup` 하나로 검사한다. 표: (1) 대화가 없을 때 첫 조회가 대화 하나를 만든다, (2) 있는 대화를 다시 조회하면 같은 id이고 commit이 없다 — 다른 연결의 `PRAGMA data_version`이 그대로이거나 `SetCommitNotifier` 경로로 `design_chats` 신호가 오지 않음으로 관찰한다(지금 코드에서는 실패해야 한다), (3) 다른 연결이 쓰기 잠금을 잡고 있어도 있는 대화 조회는 기다리지 않고 id를 돌려준다. `core/store` 테스트 줄은 지금 상한(6,214)과 같으므로 이 계약의 테스트 줄만큼 `core/policy/tests_test.go`의 `core/store` 상한을 올린다(TESTS.md 규칙: 같은 diff의 계약 추가). 다른 패키지 테스트 줄은 늘리지 않는다. 전체 검사는 gate가 한다.

## 4. Task

1. **`assistant-read-only` — 비서 화면이 스스로 다시 읽는 반복을 없앤다** (production 약 5~15줄 + 문서). 읽기: 이 설계 §0~3, `docs/core/design/05-storage.md`의 `design_chats.kind` 줄, `docs/core/design/12-roles.md` §12.10, `docs/core/design/18-console.md` §18.3의 `tables` 표, DESIGN §3(§3.5). 코드: `core/store/assistant.go`(`AssistantChat`, `assistantChat`). 부족한 것: 1-1~1-2. 완료 조건: §0 결과 1·3이 코드와 문서에 반영되고, `TestAssistantChatLookup`이 §3의 표를 검사하며(수정 전 코드에서 (2)가 실패), gate가 통과한다. 리뷰 전 필수 검사는 `go test ./core/store -run 'Assistant|CommitSignals' -count=1`과 `go test ./cmd/theora -run ConsoleAssistant -count=1`이다. 변경 허용 경로: `core/store/assistant.go`, `core/store/contract_assistant_chat_test.go`, `docs/core/TESTS.md`, `core/policy/tests_test.go`, `docs/core/design/05-storage.md`. touches: 같은 목록. deps: 없음.
