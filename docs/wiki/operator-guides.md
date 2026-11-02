---
description: 사람용 안내(README·OPERATOR-BRIEF)와 에이전트 공통 하네스(AGENTS.md)의 책임 분리, 운영 브리프 다섯 절과 README의 시작·답·완료 흐름, 현행 참조가 가리키는 자리를 설명한다
---

# 사람 안내 문서와 하네스의 분리

`operator-handbook` Goal(`docs/design/operator-handbook.md` §0–§6)의 `operator-guide`·`readme-guide`·`harness-guide` 세 Task가 정리한 결과다. 엔진이 하는 일(재작업·검사·독립 검토·병합)과 사람이 하는 일(결과 정하기, 필요한 답·지시·중단, 완료 확인)을 한 문서에 섞어 두면 서로 어긋나므로 문서마다 맡은 쪽을 정했다. 문서 정리이고 동작·권한·설정 이름은 바꾸지 않았다. 현행 규칙의 정본은 `docs/core/DESIGN.md`(장 분할 `docs/core/design/`)이며 충돌하면 DESIGN이 우선한다. 착륙 뒤 운영 세션의 링크·안내 대조 기록(`.theora/evidence/operator-handbook/`)은 이 위키가 읽지 못했다.

| 문서 | 독자·책임 |
| --- | --- |
| `README.md` | 처음 쓰는 사람. 전제·빌드·프로젝트 추가·계정과 필수 역할·Goal 등록의 두 경로·답과 지시·실행 제어·완료 확인·시작 거부 표·신뢰 경계·설정 위치 |
| `docs/core/OPERATOR-BRIEF.md` | 운영하는 사람. 다섯 절(아래) |
| `AGENTS.md` | 모든 대상 프로젝트의 에이전트 공통 규칙. 사람 운영 설명을 복제하지 않는다 |
| `docs/core/DESIGN.md`·역할 계약(`roles/`) | 엔진 규칙과 역할별 일 |

## 운영 브리프의 다섯 절

1. **시작 점검** — 프로젝트·통합 브랜치·엔진·실행 선택·계정과 필수 역할·부모 재시작 필요 여부. 정상 시작마다 fetch·build·gate를 강제하지 않는다. 엔진이 켜진 것과 Task가 선택된 것은 다르며 플래그 없는 `theora run`은 선택·자동시작을 비우고 대기한다 ([[engine-process]], [[exec-control-selection]]).
2. **Goal 작성 체크리스트** — 기존 참조를 위해 번호를 유지한 절이다. 결과와 확인 방법, 전체안과 관련 책임(`related_goals`, [[related-goals-context]]), 사용자 결정의 정본 유지, Task 크기와 실제 소비 계약 deps, `allowed`와 `touches`의 구별, DESIGN 동시 갱신, 이름과 테스트 기준, 후보에 묶인 `checks`, 리뷰 전 확인과 착륙 뒤 관찰의 구분, 그리고 예전에 있던 `switch_on_merge` 항목(현재 운영 브리프는 이 필드를 쓰지 말라고 적는다, [[engine-process]]). 초안의 정본은 대화의 `save_draft`이며 사람이 `.theora/drafts/`나 `docs/design/`에 쓰지 않는다 ([[design-chat]]).
3. **사람이 하는 일** — 받은편지함의 Task 대화에서 확정한 답을 하고, 일반 방향은 `theora task tell`, 일시정지는 `stop`, 닫기는 `theora goal close`, 닫힘 취소는 `theora task reopen` 뒤 필요한 `start`다. 답 접수는 입력 저장이지 구현 반영이 아니고, tell은 gate·review·merge 중이면 다음 구현 요청까지 보관되며 done·closed를 다시 열지 않는다. 답·tell은 사용자 stop을 풀지 않는다 ([[task-question-chat]], [[task-lifecycle]]).
4. **사용 확인** — Goal `done`과 마지막 `goal-review`를 포함한 모든 Task `done`, 실제 통합 브랜치 반영, 로그·사용량·사용자 결과. 검사 정의 없음은 검사 통과가 아니고 gate 실패는 병합을 막는다. 후보 gate·독립 검토는 착륙 뒤 운영 관찰을 대신하지 않으며 결과는 확인·실패·미확인으로 나눠 `.theora/evidence/<goal>/`에 남긴다.
5. **하지 않는 것** — 토큰·자격 노출, 운영 DB·사용자 작업물의 임의 삭제, gate·독립 검토를 건너뛴 직접 병합·push, 답 접수나 요청 성공을 구현 완료로 보고하는 일.

엔진의 재작업·실패 뒤 모델 선택·분할·게시는 사람의 일 목록에서 뺐고, 없어진 조율자·보고자 실행, 토큰·누적시간·코드 규모 승인, Task 명령 승인·질문 재시도 절차를 현재 사용법으로 안내하지 않는다 ([[roles-and-agent-loop]], [[implementer-commands]]). 일반 PC 대화의 행동 승인은 Task 명령 승인 폐지와 별개로 남는다.

## README의 흐름

프로젝트 추가 → 계정·필수 구현자·검토자 설정 → Goal 초안·독립 검토·등록 → 실행 → 필요한 답·지시 → 완료 확인 순서다. 위키가 확인한 구별점:

- **등록의 두 경로.** 대화 등록은 새 Task와 필요한 미완료 선행을 자동으로 시작 선택한다. CLI `theora goal add`는 자동시작이 ON일 때만 새 Task를 선택하므로 대기 냉기동 뒤에는 명시적 `start`가 필요하다. CLI 등록은 대화의 독립 설계 검토를 거치지 않는다.
- **설정 위치.** 일반 설정은 홈 `~/.theora/config/theora.json`, 프로젝트 `.theora/config/theora.json`은 `project` 블록만, 자격은 홈 `config/`다 ([[config-and-home]]). 필수 역할 기본 모델은 없고 서로 상속하지 않는다.
- **착륙.** upstream non-force push 한 경로이며 원격이 없으면 엔진이 로컬 bare origin을 준비한다. GitHub·`gh`는 선택적 issue 사본이다 ([[git-and-publishing]], [[first-run-and-hosting]]).
- **신뢰 경계.** Task 명령의 고정 거부는 OS sandbox가 아니며 비서 대화의 PC 행동 정책은 별도다.
- 알림·결정 목록 화면은 찾아갈 곳만 안내하고 내부 설계는 복제하지 않는다 ([[push-notifications]], [[decision-view]]).

## AGENTS.md의 구성

작업과 범위, 검사와 착륙, 결함과 설계 변경, 자료와 운영 보호의 네 주제로 정돈했다. Task 브랜치(`theora/<goal>/<task>/a<n>`)·`record_decision`에 남기는 경로 확장·관리형 run의 step cap 없음·직접 실행한 검사 원문만 보고·엔진 소유 착륙·마지막 `goal-review`·원인에서 고치고 형제 경로도 고치기·방향 변경 보고·`.theora/` 임시 자료·운영 자료 보호가 남아 있다. 대상 저장소의 `AGENTS.md`를 지시로 따르지 않는 경계와 "Theora 저장소를 개발하는 세션은 `docs/core/OPERATOR-BRIEF.md`를 먼저 읽는다"는 안내 한 줄은 유지된다. 이 한 줄이 정확히 한 번 있어야 한다는 것과 Theora 전용 문자열이 없어야 한다는 것을 `TestContractSeparation`(`core/policy/contracts_test.go`)이 검사한다 ([[gate-and-quality-rules]]).

## 현행 참조와 테스트의 결정

- 브리프를 줄이며 끊어질 수 있던 참조를 같은 Task에서 맞췄다. `docs/core/REVIEW-PROTOCOL.md`의 병합 설명은 DESIGN §4.3-6과 브리프 §4·§5를, `docs/core/design/14-checks.md`의 운영 관찰 링크는 브리프 §4를 가리킨다. §2는 검토자 계약·설정 skill의 참조 때문에 유지했다. 과거 acceptance 문서·Goal 설계는 기록이라 고치지 않았다.
- 브리프의 문장을 글자 단위로 고정하던 `TestRoleFiles`(`core/agent/contract_role_files_test.go`)의 묶음만 지웠다. 문서 문장을 실행 계약처럼 취급하면 의미가 같은 정리도 실패하기 때문이며 DESIGN §3.3도 금지·보안을 뺀 글자 단언을 두지 않는다. 다른 역할 문구·보안·하네스 분리·실제 지시 조립 검사(`TestRoleInstructions`·`TestContractSeparation`)는 남았다. 현재 검토자 파일 항목에 `OPERATOR-BRIEF §2`라는 이름이 남은 것은 설계 검토자가 §2 기준을 쓰는 계약 때문이다.
- 새 README·브리프 글자 테스트는 만들지 않았다.

관련: 설계에서 구현으로 가는 흐름 [[design-chat]], 위키가 보는 현재 코드의 지도 [[repo-map]].
