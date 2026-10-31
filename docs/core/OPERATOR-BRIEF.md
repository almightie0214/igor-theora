# 운영 브리프

사람은 Goal의 결과와 확인 방법을 정하고, 필요한 답·지시·중단을 맡는다. 설계 발행·구현·재작업·검사·독립 검토·병합은 엔진이 맡는다. 등록이나 답 접수는 구현 완료가 아니다. 현행 규칙은 [DESIGN](DESIGN.md)이 정본이며 충돌하면 DESIGN이 우선한다.

## 1. 시작 점검

프로젝트 checkout에서 대상을 확인한다. 설치·개발 빌드는 [README](../../README.md), 명령·설정 상세는 [DESIGN §10](design/10-cli.md)·[§11](design/11-config.md)을 본다. 정상 시작마다 fetch·build·gate 전부를 다시 실행할 필요는 없다.

```text
theora project list
git status --short
git branch --show-current
theora status --all
```

- 프로젝트 경로와 `project.branch`를 확인한다. Theora 자체의 통합 브랜치는 `main`이다. 사용자 checkout의 변경·브랜치를 작업 대상으로 착각하거나 지우지 않는다. 착륙은 upstream에 non-force push하는 한 경로이며 원격 설정이 없으면 프로젝트 추가·엔진 참가가 로컬 bare origin을 준비한다. 불완전한 사용자 upstream은 사람이 맞춘다 ([DESIGN §9](design/09-git.md)).
- 엔진이 켜짐인지와 Task 실행 선택은 별개다. `status`의 엔진 줄·일반 관찰·선택/활동 상태를 함께 본다. `theora run`의 플래그 없는 냉기동은 선택·자동시작을 비우고 대기한다. `theora start <goal>` 또는 `theora start <goal>/<task>`로 필요한 일을 명시한다. 시작은 필요한 미완료 선행도 포함한다. `run --start`는 초기화 뒤 처음 들인 프로젝트 전체를 시작하므로 의도한 범위인지 먼저 확인한다 ([DESIGN §4.10](design/04-execution.md#410-실행-제어-계약)·[§15.1](design/15-engine.md#151-부모자식과-냉기동)).
- 콘솔 설정에서 연결 계정과 필수 역할 **구현자·검토자**의 provider/model/effort를 확인한다. 미설정 역할에는 기본 모델이 없으며 Task는 대기한다. 브라우저 로그인·자격 입력은 사람이 한다. 일반 설정은 홈 `~/.theora/config/theora.json`, 프로젝트 `.theora/config/theora.json`은 `project` 블록만, 자격은 홈 `config/`에 둔다. 홈 설정 부재는 기본값을 쓰지만 잘못된 설정은 오류다. 계정 상태는 `~/.theora/data/accounts.state`, 사용량 관측은 `~/.theora/data/core.sqlite3`의 `quotas`, 프로젝트 실행 DB는 `<프로젝트>/.theora/data/core.sqlite3`다.
- `status`에 부모 코드 변경·재시작 필요가 표시되면 사람이 `run` 부모를 재시작한다. 자식 자동 교체와 부모 재시작은 다르다. 재시작 뒤 실행 선택을 다시 확인한다. 토큰·누적시간·attempt 횟수의 증액 승인으로 막힘을 푸는 절차는 없다. 실제 context·무진전·provider 대기·캐시 비용 등의 경계는 유지된다 ([DESIGN §7](design/07-agent.md)·[§15](design/15-engine.md)).

## 2. Goal 작성 체크리스트 (등록 전)

초안은 대화에서 요청하고 설계자가 `save_draft`로 저장한 판본을 사용한다. 사람이 `.theora/drafts/`나 `docs/design/`에 직접 쓰도록 하지 않는다. 독립 설계 검토 PASS와 사람의 등록 요청을 구별한다. 등록된 로컬 Goal 카드가 정본이고 GitHub issue는 선택적인 사본이다. 기존 Goal 수정은 `theora goal show <goal>`의 현재 카드에서 시작한다 ([DESIGN §10.3–§10.4](design/10-cli.md#103-goal-입력과-등록)·[§20.5–§20.6](design/20-design-chat.md#205-초안결정-카드새-대화)).

- **결과와 확인:** 사용자 결과·대상·확인 방법·제외 범위를 적는다. 초안 저장·설계 검토·등록·실행·완료를 같은 성공으로 쓰지 않는다.
- **전체안과 관련 책임:** 상위 전체안의 정본과 관련 Goal의 현재 책임·공급 Task 계약을 초안·보완마다 대조한다. `related_goals`는 함께 읽을 등록 Goal 목록이지 deps가 아니다. 완료·닫힘·비겹침 책임도 확인하며 충돌은 현재 Goal 확대·deps 추가 전에 양쪽 미완료 spec/design/deps의 공동 개정·제거를 검토한다. 공급 Task 분할·결과 이동은 타 Goal의 소비 계약까지 본다 ([DESIGN §12.6](design/12-roles.md#126-designer)·[§20.4](design/20-design-chat.md#204-packet과-대화-문맥)).
- **사용자 결정:** 초안·보완·사람 답 접수 때 Goal 공통 결정의 원문·출처·적용 범위를 정본 spec/design에 유지해 다른 Task도 재사용하게 한다. Task 한정 허락을 확대하거나 거절한 환경정보를 반복 요구하거나 착륙 뒤 관찰을 구현 선행으로 바꾸지 않는다. 답 접수만으로 정본 반영·구현 완료를 주장하거나 자동 답을 전파하지 않는다.
- **Task와 의존:** 한 구현 실행에 맞는 의미 있는 크기(대략 production 300줄)로 나눈다. deps는 실제 소비 계약에만 두고 Task 단락에 그 계약을 적는다. 교차 Goal의 `goal-review` 전체 완료가 필요한 이유도 적는다. 파일 겹침·등록 순서만으로 선행을 만들지 않는다. 여러 Task의 마지막 `goal-review`는 엔진이 붙인다.
- **경로:** `allowed`는 계획한 변경 경로, `touches`는 확실히 바꿀 파일·디렉터리의 동시 실행 배제 선언이다. 인터페이스·필드·CLI 매핑 등 필요한 파일과 읽을 DESIGN 절 번호를 Task에 적는다. 상세 경로·언어 표 작성은 [DESIGN §12.6](design/12-roles.md#126-designer)과 설계자의 `draft` 규칙을 따른다.
- **현행 규칙:** 동작을 바꾸는 Task의 allowed·touches에 해당 DESIGN 장을 넣고 같은 Task에서 현재 동작과 이유로 고친다. 날짜·이력·Goal 설계 링크는 DESIGN에 넣지 않는다. 발행된 Goal 설계는 done 뒤에도 결정 기록으로 남긴다. schema/config 예제처럼 테스트가 읽는 문서는 소비 코드와 같은 Task에서 바꿔 중간 상태를 깨뜨리지 않는다.
- **이름과 테스트:** [DESIGN §3](design/03-budgets.md)의 금지어 없는 식별자·파일명·필수 테스트 이름, 구조 하드 상한과 필요한 테스트 기준을 따른다. 같은 외부 약속은 기존 계약의 표를 다른 결과·실패 입력으로 확장하고 새 외부 약속만 새 계약과 TESTS.md 항목을 둔다. 문장 존재만으로 동작을 검사하지 않는다.
- **검사와 근거:** spec에 “전체 검사는 gate가 한다”를 적는다. 리뷰 전 필수 argv는 Task 카드 `checks`와 설계 Task 단락에 같은 목록으로 둔다. 구현자가 자기 도구로 그대로 실행할 수 있고 설계자가 현재 main에서 직접 exit 0을 확인하며, 후보 revision의 `Gate results:`로 검토자에게 근거가 전달되는 검사만 넣는다. gate의 전체 검사를 중복 등록하지 않는다. 같은 후보의 포함 가능한 Go 검사는 한 번 충족할 수 있지만 원래 argv와 실제 명령·충족 여부·원문을 연결하고 별도 실행으로 꾸미지 않는다. gate 파일이 없으면 checks도 미실행이다 ([DESIGN §6](design/06-gate.md)·[§12.6](design/12-roles.md#126-designer)).
- **확인 시점:** 리뷰 전 필수와 착륙 뒤 운영 관찰의 담당·환경·결과·근거를 나눈다. 도구 밖 필수 수동 확인은 등록 전에 사람과 정하고, 미결정을 구현자에게 면제받도록 넘기지 않는다. 자동 검사로 수동 확인을 대신하거나 사후로 옮기지 않는다 ([DESIGN §14.3–§14.4](design/14-checks.md#143-리뷰-전-필수-확인과-근거)).
- **중간 상태:** 엔진을 바꾸는 Task마다 가동 가능한 상태를 남긴다. 후속이 새 엔진 동작·기본 계약을 소비해야 할 때만 `switch_on_merge: true`를 쓰고 그 병합을 포함한 실행 바이너리로 교체될 때까지 기다린다. 그 밖의 재빌드 시점은 Goal done이다. 코드 규모·토큰/누적시간 승인 대신 구조 상한·gate·독립 검토를 유지한다 ([DESIGN §15.4](design/15-engine.md#154-재빌드와-교체-시점)).

## 3. 사람이 하는 일

받은편지함의 **Task 대화** 링크에서 필요·이유·추천과 현재 질문을 읽고 확정한 답을 한다. 모호하면 설계자와 뜻을 확인하며, 추천을 읽거나 알림을 숨긴 것만으로 답하지 않는다. 대화 표시가 아직 없으면 받은편지함의 Task 상세에서 질문·추천·이유를 확인한다. 결정의 근거는 콘솔 결정 목록·Task 결정 탭에서도 읽을 수 있다.

- 로그인·계정/권한·비용·결과/화면·환경 변경은 사람이 판단한다. 실제 브라우저 로그인·계정 변경·결제·비밀 입력도 사람이 한다. Task 대화는 확정된 사람 답만 접수한다. 접수는 입력 저장이지 환경 작업 성공·구현 반영·Task 성공이 아니다.
- 일반 방향 지시는 `theora task tell <goal>/<task> "<지시>"` 또는 Task 상세 작성란으로 보낸다. 빈 지시는 거부된다. 첫 구현 run 전에도 저장되며 gate·review·merge 중이면 다음 구현 본 요청까지 보관된다. tell은 진행 중 attempt를 끊거나 새 수정 round를 강제하지 않고 done·closed를 다시 열지 않는다. 미답 질문이 있으면 상세/tell이 가장 이른 미답에 연결될 수 있으므로 특정 질문의 답은 Task 대화에서 확인해 보낸다.
- 답·tell 자체는 사용자 stop·선택 해제를 풀지 않는다. 계속하려면 의도한 범위를 다시 시작하고 상태를 확인한다. 입력이 저장됐는지와 다음 구현 요청에 전달·반영됐는지는 Task 대화·상세·로그에서 나눠 확인한다 ([DESIGN §10.4](design/10-cli.md#104-등록본-수정과-사람의-결정)·[§12.6](design/12-roles.md#126-designer)).

| 목적 | 사람의 명령과 확인 |
| --- | --- |
| 일시정지/선택 해제 | `theora stop <goal>` 또는 `theora stop <goal>/<task>`. 지정 범위만 해제하며 함께 시작한 선행까지 자동 정지하지 않는다. 프로젝트 전체 `theora stop`은 자동시작도 OFF로 저장한다. 중단·정리가 끝났는지 status에서 확인한다. |
| 이어 실행 | `theora start <goal>` 또는 `theora start <goal>/<task>`. 필요한 미완료 선행도 포함한다. start/stop 성공은 요청 접수이지 실제 시작·정리 완료가 아니다. |
| 닫기 | 실행 중이면 먼저 stop하고 정리를 확인한 뒤 `theora goal close <goal> "<이유>"`. running Task가 있으면 거부되며 done은 두고 미완료 Task를 닫는다. 닫힘은 완료가 아니다. |
| 닫힘 취소 | 닫힌 Task만 `theora task reopen <goal>/<task>` 후 필요한 `theora start <goal>/<task>`. 의존에 따라 ready/pending·attempt 0으로 열지만 미선택이며 자동 실행되지 않는다. 일반 blocked의 재시작과 다르다. |
| 사양 변경/새 작업 | 대화에서 초안·독립 검토·등록/갱신을 거친다. CLI 갱신은 `theora goal update <patch.json>`이며 바꿀 부분만 보낸다. Goal review 시작 뒤 design 변경은 거부되므로 필요하면 닫고 새 Goal로 설계한다. |

Task 구현 명령에는 사람의 개별 명령 승인을 요구하지 않는다. 비서의 일반 PC 행동 판정·승인 정책은 별개다. 엔진의 재작업·실패 판단·게시를 사람이 대신하지 않으며 막힘은 상태·원문과 함께 확인한다.

## 4. 사용 확인

- 콘솔 Goal 카드와 `theora status <goal>`에서 Goal `done` 및 마지막 `goal-review`를 포함한 모든 Task의 `done`을 확인한다. Task 하나인 Goal은 그 Task의 독립 검토가 Goal 검토다. 여러 Task의 최종 검토 PASS는 수정·병합 없이 done일 수 있다. 등록·설계 검토 PASS·닫힘을 완료로 세지 않는다.
- 실제 통합 브랜치 반영은 Task 상세·`MERGED_COMMIT`·성공 merge run 범위와 upstream을 대조한다. 사용자 checkout이 자동으로 전진하지 못한 경우는 게시 실패와 구별한다. 병합 정본은 [DESIGN §4.3-6](design/04-execution.md#43-6-merge), 검토 절차는 [REVIEW-PROTOCOL](REVIEW-PROTOCOL.md)이다.
- `theora log <goal>/<task>`와 `theora usage <goal>`, 콘솔 상태·로그·사용량 및 사용자 결과를 확인한다. provider 거부는 해당 run의 상태·오류 원문으로 확인하되 자격·토큰은 노출하지 않는다. 문서와 현재 동작의 차이를 기록하고 코드 결함은 후속 Goal로 다룬다.
- 검사 정의 없음은 검사 통과가 아니며 독립 검토는 그대로 필요하다. 정의가 있는데 gate가 실패한 것은 병합을 막는 실패다. 후보 gate·독립 검토의 성공은 새 판본의 실제 사용 확인이나 선행 Goal의 미실행 운영 관찰을 대신하지 않는다. UI가 바뀐 Goal만 [REVIEW-PROTOCOL §8](REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 착륙 뒤 검수를 따른다.
- 운영 관찰은 운영자가 새 실행 판본·실제 사용 환경에서 한다. `.theora/evidence/<goal>/`에 revision·환경·확인 항목·명령/관찰 원문·개입/결정·제품 문제·남은 사람 일을 남긴다. **확인·실패·미확인**을 구별하고 미실행은 완료로 쓰지 않는다. 후보 검사와 착륙 뒤 관찰을 따로 보고한다.

## 5. 하지 않는 것

- 토큰·자격 값 읽기/출력·외부 전송, 브라우저 로그인 대행, 비밀을 대화나 증거에 남기는 일.
- 운영 DB·설정·events의 임의 변경, 미정산 자료·사용자 작업물·stash·worktree·salvage의 임의 삭제. 운영 관찰을 위해 원본 자료를 시험 대상으로 바꾸지 않는다.
- gate·독립 검토를 건너뛴 직접 병합·main push·force push. 정상 프로젝트 추가의 초기화와 엔진 소유 설계 발행·Task 병합·위키 게시를 구현자의 임의 commit/push 권한으로 해석하지 않는다.
- 답 접수·명령 요청 성공·검사 생략을 구현 완료나 운영 확인 성공으로 바꾸어 보고하는 일. 필요한 제품 수정은 설계·검토·등록 경계로 보내며 숨은 수동 수정으로 우회하지 않는다.
