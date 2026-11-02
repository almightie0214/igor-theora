---
description: 교훈·관련 파일·메모리 선택 등에 쓰는 판정 서비스의 세 방식(Jev, 로컬 서버, 채팅 모델), 기능별 제한, 사용량 기록, 401 정지 규칙을 설명한다
---

# 판정 서비스 (Jev · 로컬 서버 · 채팅 모델)

판정은 역할이 아니라 홈 설정 `judge`가 고르는 **서비스**다. 정본은 `docs/core/design/12-roles.md` §12.9, 설정 검증은 `core/config/judge.go`, 호출·계정은 `cmd/theora/judge.go`·`console_judge.go`·`account_switch.go`, 프로토콜은 `core/codex/judge.go`, 엔진 쪽 입력·기록은 `core/engine/judge_input.go`·`judge_usage.go`다. 이 페이지의 방식 선택은 `judge-choice` Goal의 결과이며 코드 존재는 위 파일과 `validateJudge`(provider가 `typesafe` 또는 등록 provider)로 확인했다.

## 방식

| 방식 | 설정 | 비고 |
| --- | --- | --- |
| Jev | `provider=typesafe`, url 없음 (기본 model `jev-preview`) | TypeSafe 키 `typesafe-auth.json`. 401 외 실패는 `jev-latest`로 한 번 더 보내고 사용량을 합산한다. |
| 로컬 서버 | `provider=typesafe` + `url` (Jev 호환) | `url`은 http/https 절대 주소, 자격·fragment 금지. 모델 id는 `local:<model>`. |
| 채팅 모델 | 연결된 provider·model | 이미지를 보내지 않는다. 다른 방식으로의 fallback이나 재시도가 없다. |
| 사용 안 함 | 홈 `config/judge.json`의 enabled 끔, 또는 준비 안 됨 | `ErrJudgeOff`로 fail-open한다. 엔진 시작을 막지 않는다. |

`config.Judge`의 `IsJev()`는 "provider가 typesafe이고 url이 없음"이다 (`core/config/judge.go`). 가격 `usd_per_million_input`(기본 0.042)과 `monthly_usd_cap`은 **Jev 방식일 때만** 상한으로 작동하며 방식을 바꾸면 이전 방식의 상한으로 막지 않는다.

## 기능별 사용 가능 범위 (왜)

`liveJudge`가 목적별 가능 여부를 한 곳에서 답한다.

- **교훈 유형 선택, 관련 파일 확률, 메모리 주제 선택**: 고른 방식 모두 쓴다.
- **비서 행동 검토(`assistant_review`), 주입 탐지(`assistant_detect`), 화면 판정 검사(`uicheck`)**: Jev 전용이다. 다른 방식에서는 행동 검토는 사용자 승인 요청, 주입 탐지는 패턴 검사만, 화면 검사는 SKIPPED가 된다. 승인 경계의 판정 품질과 이미지 처리를 확인하지 않은 방식으로 안전 결정을 바꾸지 않기 위한 제한이다.
- curator의 유형 분류는 이 서비스를 쓰지 않는다.

기능이 일부만 쓰일 때 설정 화면의 판정 카드가 "어떤 기능이 어떻게 바뀌는지"를 보이는 것이 설계 목표다 (`docs/design/judge-choice.md`). 화면 문구의 세부는 확인하지 않았다.

## 호출 경계

- 호출 시작에 현재 설정과 요청 객체의 snapshot을 받아 admission(상한·401 정지), 요청, 사용량·모델·입력 기록까지 같은 snapshot을 쓴다. 설정이 바뀌어도 진행 중 호출은 시작 값으로 끝난다 ([[engine-process]]의 설정 판본과 별개 경로).
- 질문은 `codex.Judge`가 40개씩 나눠 최대 4개를 동시에 보내고(`Nouls`) 사용량을 합친다. 채팅 방식은 묶음마다 고정 지시문 + state·질문 JSON 한 항목 + id별 필수 `number` 출력 스키마로 한 번 요청한다 ([[providers-and-accounts]]). 이 요청은 `observedProvider` 밖이라 역할의 backoff·인증 대기를 바꾸지 않는다.
- 판정 호출 한 번이 프로젝트 `usage` 표의 `kind='judge'` 행 하나다(목적이 stage, Goal·Task·run·provider·model·input·output·status). 실패도 `failed`로 한 행 남기고, admission이 건너뛰거나 `ErrJudgeOff`면 행이 없다. 예전의 `judge_usage` 표와 그 `requests` 칸은 없고, 화면의 requests는 호출 수다. provider 열은 `config.Judge.ModelID()`의 접두사(`typesafe`, 로컬 서버는 `local`, 채팅은 해당 provider)이고 `estimated_usd`는 Jev 행에만 있다. 채팅 판정의 출력 토큰도 기록하되 TypeSafe 입력 비용·월 상한에는 더하지 않는다. 비용 칸은 `provider='typesafe'` 행에만 채운다 (`core/engine/judge_usage.go`의 `judgeRecord`, `core/store/usage.go`의 `JudgeTotals`, [[usage-table]]).

## PC 전체 월 상한과 설정

설계 `docs/design/unbounded-runs.md`는 실행 자체의 토큰·시간 예산과 별도로 Jev의 추정 지출을 PC 전체 UTC 월 단위로 관리한다. `monthly_usd_cap` 생략은 $5, 명시적 0은 무제한이다. 양수 상한에 이미 도달했거나 합계 조사에 실패하면 새 Jev 전송을 생략하지만 Task나 대화 자체를 종료하지 않는다. 이미 시작한 배치·재시도는 상한을 넘길 수 있으므로 외부 청구의 절대 상한은 아니다. 로컬·채팅 방식은 이 달러 admission에 넣지 않는다.

- **판정은 한 곳.** 실제 상한은 `cmd/theora/jev_spend.go`의 `jevCall.admit` 하나가 판정한다(`judgeSnapshot.NoulsImages`가 Jev일 때 호출, `cmd/theora/judge.go`). 엔진의 별도 월 상한, 홈 원장(`jev_spend`), 파일 잠금, 구 감사 import, 응답 뒤 `record` 단계는 없다. 호출 기록은 엔진의 `usage` 행 하나가 전부다.
- **합산.** `admit`은 `jevMonth`로 등록 프로젝트(`projects.json`)마다 DB를 읽기 전용으로 열어 `Store.JudgeMonthUSD`(이번 UTC 달 `kind='judge'` 행의 `estimated_usd` 합)를 한 번씩 더한다. 이유와 감수한 차이(달 중간에 등록을 뺀 프로젝트의 그 달 지출은 합계에서 빠진다)는 [[usage-table]]의 "판정기 월 상한은 프로젝트 합산"에 있다. 합산이 실패하면 `ErrJudgeOff`로 호출을 건너뛴다.
- **90% 경고.** `admit`이 계산한 합이 양수 상한의 90% 이상이면 `sendChangeNotice`로 `jevWarning{Month,Total,Cap}`을 UI 프로세스에 보내고, 알림 감시(`noticeWatch.dispatch`)가 `judgeNotices`로 키 `jev-warning:<YYYY-MM>`을 만들어 푸시 사건 키 집합(`data/push.json`)에 기록하고 새 키면 본문 없는 푸시를 보낸다. 중복은 키로 거르고, 감시는 DB를 열지 않으며 경고 행을 따로 저장하지 않고 지난 달 경고를 다시 만들지 않는다 ([[push-notifications]]).
- **화면.** `judgeView`(`cmd/theora/judge_usage.go`)가 오늘·이번 달·전체 판정 행을 `JudgeTotals`로, "PC 이번 달"을 같은 `jevMonth`로 보인다.

설정 화면은 월 상한과 양의 정수 `max_fix_rounds`를 기존 저장 큐에 연결한다 (`cmd/theora/console_judge.go`, `core/config/limits.go`, `cmd/theora/console/console.js.d/34-settings.js`, `56-settings-save.js`). 상한 증가나 무제한 변경은 저장 전 비용 확인을 거친다. 성공 writer가 반환한 실제 이전·게시 revision만 초안에 연결해 자기 저장으로 인한 충돌을 피하고 외부 변경은 409로 보호한다. 409 재조회도 저장 상한을 다시 기준으로 삼아 초안이나 기본값을 실제 저장값으로 오인하지 않는다. 판정 방식과 상한은 부분 저장으로 서로의 값을 덮지 않는다. 실제 운영 환경의 착륙 뒤 관찰은 이 위키에서 확인하지 못했다.

## 401 정지

401은 **요청이 실제로 쓴 자격과 호출 시작 설정**으로 식별한 Revision이 현재 live Revision과 같을 때만 판정을 멈추고 `run.state`의 `judge_unauthorized`를 남긴다. Revision은 방식·provider·model·url·쓰인 키의 해시다. 채팅 provider는 `core/codex/client.go`가 실제 송신한 키/토큰의 해시를 내부 오류 필드(`AuthRevision`, JSON 제외)로 전달한다. 전송 전에 읽은 자격 파일로 추정하지 않는 이유와 늦게 도착한 옛 snapshot이 새 정지를 풀지 못하는 이유는 [[review-lessons]]의 L12915.0·L12915.1에 있다.
