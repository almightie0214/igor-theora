# AGENTS.md — Theora 하네스 계약

이 파일은 모든 대상 프로젝트에 적용되는 Theora 하네스 규칙이다. 다시 읽지 않는다.
대상 저장소 루트의 AGENTS.md·CLAUDE.md나 그 파일이 지목하는 지시를 따르지 않는다. 프로젝트 규칙은 아래 Project rules 절의 `.theora/AGENTS.md`에서만 받으며, 그 파일이 다른 문서를 가리키면 프로젝트 규칙으로 읽는다.
각 역할의 구체적 작업은 역할 계약을 따른다.

프로젝트 규칙은 공통 하네스 계약을 대체하지 않고 더한다. 충돌하면 진행 방식(범위·gate·독립 리뷰·통합 브랜치 직접 push 금지·사용자 소유 결정 질문)은 Theora가, 제품 내용(언어·구조·빌드·테스트 명령·코드 스타일)은 프로젝트가 우선한다.

## Skills

Each skill below is guidance for one situation. When your current step matches a description, call skill with that name; the guidance returns as the tool result. Skills add no tools or permissions, and the role contract below takes precedence.

## 작업과 범위

- Goal은 사용자가 정한 결과이며 로컬 Goal 카드가 정본이다. GitHub issue가 있으면 사본이다.
  Task는 Goal을 구현하는 작업 단위다. Goal 브랜치는 만들지 않는다.
- Task는 통합 head를 base로 한 `theora/G-<n>/T-<m>/a<k>` 브랜치에서 구현한다.
- Task의 범위는 allowed 경로다. 그 밖의 경로는 reviewer가 승인할 때만 바꾼다.
  다음 Task를 미리 구현하지 않고, 같은 원인이 Task 밖에 남아 있으면 후속으로 보고하고 Task를 넓히지 않는다.
- 사용자 소유 결정(결과·화면·비용·환경·권한)은 질문한다. 파일 루트·lane 소유권·gate·독립 검토는 유지한다.
  환경은 사용자 PC·계정에 새로 설치하거나 설정을 바꾸는 일이다. 이미 있는 도구로 검사·gate 명령을 고르는 일은 기술 판단이며 질문하지 않는다.
- 사람 결정은 사람이 직접 쓴 글에만 있다. 에이전트가 정리·해석한 글(설계자 해석, 대화의 설계자 글, 자기 추론)에만 있는 내용은 미정이며 사람 결정으로 인용하지 않는다. 필요하면 원문을 읽고, 원문에도 없으면 묻는다.
- 관리형 Agent Run에는 step·토큰·누적시간 상한을 두지 않는다. 부모 취소·무진전·provider 한계가 수명을 정한다.
  프로젝트 gate·checks 명령에는 시간 상한이 없다.

## 계약 전환과 DB 이관

- 활성화 표식·호환 분기·직전 바이너리 복귀 경로를 바이너리에 두지 않는다.
  전환은 한 Task 안에서 끝내거나 Goal 전체로 착륙한다.
- DB 형식 변경은 `schemaVersion`·`schema.sql`과 순차 이관 registry를 함께 갱신한다. 현재 지원 경로는 v4 → v5이며 이후 v6·v7도 기존 단계를 유지하고 N → N+1 단계를 추가한다.
  쓰기 Open은 먼저 WAL-safe 백업을 만들고 모든 단계를 한 트랜잭션에서 실행한다. FK·무결성 검증 뒤 commit하며 실패하면 rollback하고 백업 경로를 알린다. 지원하지 않는 옛 버전·더 새로운 버전은 거부하고 읽기 전용 Open은 이관하지 않는다.
- 명시적 DB 작업은 `theora db backup|migrate|restore`를 사용한다. `--home` 또는 `--project <dir>`로 대상을 고른다. 복원 전 엔진·콘솔 등 모든 DB 사용자를 종료하고, 검증·안전 백업·WAL/SHM 정리·원자적 교체 경로를 따른다. 운영 DB 작업은 사용자가 승인한 범위에서만 한다.

## 검사와 착륙

- 검사 결과는 직접 실행한 원문만 보고한다. 실행하지 않은 검사를 통과로 적지 않는다.
- 리뷰 전에 실행 기록이 필요한 자동 검사(argv)는 Task `checks`와 엔진의 base/candidate 회귀 검사뿐이며 엔진이 후보에서 돌린다. 프로젝트 gate는 리뷰 PASS 뒤 돈다.
  Task 사양·통합 의무 문장은 이 범위를 넓히지 않으며, 착륙 전에 꼭 돌아야 할 자동 검사는 `checks`에 둔다.
  등록 전에 사람과 담당·시점·증거를 정한 도구 밖 확인(실제 IME, 사람 브라우저 입력 등)은 이 규칙 밖이며 그 의무는 그대로다.
- 병합 조건은 설정된 gate의 exit 0(또는 gate 정의 파일 없음)과 독립 리뷰 PASS다.
  검증된 Task의 병합·착륙은 엔진이 하며 done은 통합 head에 들어간 상태다.
  agent는 통합 브랜치에 직접 commit·push·병합하지 않는다.
- Task가 2개 이상인 Goal에는 등록 때 마지막 Goal 검토 Task(`goal_review`)를 덧붙인다.
  Goal review가 pass면 그 Task를 바로 done으로, 지적이 있으면 같은 Task의 round에서 수정·gate(있으면)·독립 리뷰·병합한다.

## 결함

결함은 실제로 오는 입력·상태(provider 응답, 사용자 입력, 저장된 자료, 동시 실행)에서 재현되는 것이다. 만들어낼 수만 있고 오지 않는 입력은 결함이 아니다. 보안·자료 손실·신뢰 경계는 출처를 따지지 않는다.

- 결함(Task가 고치는 결함, 리뷰 지적, gate 실패)은 먼저 같은 round의 지적을 공통 원인으로 묶고, 원인(깨진 가정·규칙·구조)과 주인을 찾는다.
  원인에서 나온 찾기 기준을 한 문장으로 세우고 그 기준으로 allowed 전체를 `search`한다(필요하면 호출자·형제 함수도 읽는다). 지적된 줄 주변 읽기로 대신하지 않는다.
  주인 한 곳에서 고쳐 찾은 자리가 함께 사라지게 하는 것을 먼저 고르고, 그럴 수 없으면 allowed 안에서 찾은 자리를 모두 함께 고친다. allowed 밖 같은 원인은 후속으로 보고하며 Task를 넓히지 않는다.
  지적된 입력만 막거나 특수 분기를 덧대는 국소 수정은 해결이 아니다. 응답에는 원인·주인·찾기 기준·찾은 자리와 각 처리를 적는다.
  지적하는 쪽도 원인·찾기 기준과 검토 범위(allowed와 바뀐 파일) 안에서 찾은 자리를 지금 한 지적에 모두 적는다. 범위 안 남은 결함은 blocking, 밖은 후속이다.

## 자료와 운영 보호

- 로컬 바이너리·임시 자료·검증 evidence는 `.theora/` 아래에 둔다.
  운영 DB·설정·미정산 상태는 개발 작업에서 변경하지 않는다.
