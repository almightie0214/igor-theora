# 운영 브리프

사람은 Goal의 결과와 확인 방법을 정하고, 필요한 답·지시·중단을 맡는다. 구현·재작업·검사·독립 검토·병합은 엔진이 맡는다. 등록이나 답 접수는 구현 완료가 아니다. 목표 구조는 [DESIGN](DESIGN.md)을 본다.

## 1. 시작 점검

프로젝트 checkout에서 대상을 확인한다. 설치·개발 빌드는 [README](../../README.md), 명령·설정은 [DESIGN §10·§11](DESIGN.md#10-cli)을 본다.

```text
theora project list
git status --short
git branch --show-current
theora status --all
```

- 프로젝트 경로와 `project.branch`를 확인한다. Theora 자체의 통합 브랜치는 `main`이다. 사용자 checkout의 변경·브랜치를 작업 대상으로 착각하거나 지우지 않는다.
- 엔진이 켜짐인지와 Task 실행 선택은 별개다. `theora run`의 플래그 없는 냉기동은 선택을 비우고 대기하므로 `theora start G-<n>` 또는 `theora start G-<n>/T-<m>`(단일 `T-<m>`·프로젝트 접두 `<PREFIX>-<n>` 허용)으로 필요한 일을 명시한다. 시작은 필요한 미완료 선행도 포함한다.
- 콘솔 설정에서 연결 계정과 필수 역할 **구현자·검토자**의 provider/model/effort를 확인한다. 미설정 역할에는 기본 모델이 없으며 Task는 대기한다. 브라우저 로그인·자격 입력은 사람이 한다. 일반 설정은 홈 `~/.theora/config/theora.json`, 프로젝트 `.theora/config/theora.json`은 `project` 블록만, 자격은 홈 `secrets/`에 둔다. 모르는 설정 키는 오류다.
- 업데이트가 실패하면 백업한 바이너리·DB를 복원한다. 직전 바이너리 자동 복귀는 없다. schema v3 자료를 v4 번호 정본으로 옮길 때는 먼저 실행 중인 `theora run` 부모(Ctrl+C 또는 콘솔 엔진 중지)와 콘솔(`theora ui stop`)을 각각 종료하고 `theora status`·프로세스 확인으로 엔진·콘솔이 모두 완전히 내려갔는지 확인한다(`theora stop`은 실행 선택 해제 요청 접수일 뿐 프로세스 종료가 아니므로 그 출력만으로 판단하지 않는다). 종료를 확인한 뒤 `<dir>/.theora/data/core.sqlite3`(-wal/-shm 포함)·`.theora/`·`~/.theora/data/core.sqlite3`(-wal/-shm 포함)·`~/.theora/lessons`를 백업하고 `go run ./scripts/convert-numeric-ids --project <dir> --home ~/.theora`를 실행한다(여러 프로젝트가 같은 홈을 공유하면 프로젝트마다 `--home ~/.theora`를 함께 실행해 이미 v4인 홈 DB는 보존하고 각 프로젝트의 공유 교훈을 갱신하며, 홈 DB만 옮길 때는 `go run ./scripts/convert-numeric-ids --home ~/.theora`로 실행한다). 변환이 끝난 뒤 새 바이너리를 빌드·기동한다.

## 2. Goal 작성 체크리스트 (등록 전)

초안은 대화에서 요청하고 설계자가 `save_draft`로 저장한 판본(`D-<k>`)을 쓴다. 독립 설계 검토 PASS와 사람의 등록 요청을 구별한다. 등록된 로컬 Goal 카드가 정본이고 GitHub issue는 사본이다. 기존 Goal 수정은 카드를 `theora goal show G-<n>`, 설계 본문을 `theora goal show G-<n> --design`으로 각각 읽고 거기서 시작한다.

- **결과와 확인:** 사용자 결과·대상·확인 방법·제외 범위를 적는다. 초안 저장·설계 검토·등록·실행·완료를 같은 성공으로 쓰지 않는다.
- **관련 Goal:** 관련 Goal의 현재 책임과 겹치면 이 Goal을 키우거나 deps를 더하기 전에 겹치는 미완료 spec을 고친다.
- **Task와 의존:** 한 구현 실행에 맞는 크기(대략 production 300줄)로 나눈다. deps는 실제 소비 계약에만 두고 설계 본문의 해당 Task 한 줄에 그 계약을 적는다. 파일 겹침·서술 순서만으로 선행을 만들지 않는다.
- **경로:** `allowed`가 Task의 범위다. 필요한 파일을 모두 넣고 그 밖은 넣지 않는다. 구현 중 밖의 경로는 reviewer 승인이 있어야 바꿀 수 있으므로 등록 전에 빠짐없이 적는다. `touches`는 동시 실행 배제 선언이다.
- **호환 코드 없음:** 활성화 표식·호환 분기·이관 코드를 계획하지 않는다. 전환은 한 Task 안에서 끝내거나 Goal 전체로 착륙한다. DB 변경은 `schema.sql`과 바이너리 밖 일회성 스크립트로 계획한다. `switch_on_merge`는 쓰지 않으며 엔진은 Goal done 뒤 재빌드한다.
- **이름과 테스트:** 구조 하드 상한은 [DESIGN §3](DESIGN.md#3-코드와-테스트-규칙)을 따른다. 테스트는 동작을 검사하며 문서 문장을 검사하지 않는다.
- **검사:** spec에 "전체 검사는 gate가 한다"를 적는다. 엔진은 리뷰 전에 Task checks와 2a base/candidate 회귀 검사를 후보에서 돌리고, 프로젝트 gate는 리뷰 PASS 뒤에 돌린다. 리뷰 전 필수 argv는 Task `checks`에 두고 등록 전에 현재 main에서 exit 0을 확인한다. gate 파일이 없어도 checks는 실행된다. checks와 정의의 `go test`는 `-timeout=0`을 명시한다. theora.gate.json이 있으면 등록 전에 현재 main에서 `theora gate --all`을 돌린다. 명령이 시작하지 못하는 gate(실행 파일·정의 문제)는 Task가 고칠 수 없으므로 main에서 먼저 고친다.
- **확인 시점:** 리뷰 전 필수와 착륙 뒤 운영 관찰의 담당·환경·결과·근거를 나눈다. 도구 밖 수동 확인은 등록 전에 정한다.
- **성능:** 새 반복 작업은 [DESIGN §16](DESIGN.md#16-성능-예산)의 예산 안에서 호출·쿼리·연결 수를 적는다.

## 3. 사람이 하는 일

받은편지함의 질문 줄에서 **Goal 대화**를 연다. Task 상세의 질문과 보드의 답 대기 줄에서도 같은 대화를 열 수 있다. 답할 Task와 질문을 확인하고 필요·이유·추천을 읽은 뒤 확정한 답을 보낸다. 설계자가 답글과 함께 Task 입력을 접수했는지 확인한다. 추천을 읽거나 알림을 숨긴 것만으로 답하지 않는다.

- 로그인·계정/권한·비용·결과/화면·환경 변경은 사람이 판단하고, 실제 브라우저 로그인·결제·비밀 입력도 사람이 한다. 답 접수는 입력 저장이지 Task 성공이 아니다.
- 일반 방향 지시는 `theora task tell G-<n>/T-<m> "<지시>"`(단일 `T-<m>`·프로젝트 접두 `<PREFIX>-<n>/T-<m>` 허용) 또는 Task 상세 작성란으로 보낸다. tell은 진행 중 attempt를 끊지 않고 done·closed를 다시 열지 않는다.
- 답·tell은 사용자 stop·선택 해제를 풀지 않는다. 계속하려면 다시 시작한다.

| 목적 | 명령 |
| --- | --- |
| 일시정지/선택 해제 | `theora stop G-<n>` 또는 `theora stop G-<n>/T-<m>`(단일 `T-<m>`·프로젝트 접두 허용). 프로젝트 전체 `theora stop`은 자동시작도 끈다. gate·checks 진행 중 stop은 그 검사를 멈춘 자리와 함께 실패로 남기고, 다시 start하면 구현자가 그 자리부터 본다. 정리가 끝났는지 status에서 확인한다. |
| 이어 실행 | `theora start G-<n>` 또는 `theora start G-<n>/T-<m>`. 성공 출력은 접수이지 시작 완료가 아니다. |
| 닫기 | 실행 중이면 먼저 stop한 뒤 `theora goal close G-<n> "<이유>"`. done은 두고 미완료 Task를 닫는다. 닫힘은 완료가 아니다. 엔진이 Task를 막는 경로는 이것뿐이다. |
| 닫힘 취소 | `theora task reopen G-<n>/T-<m>` 후 필요하면 `theora start G-<n>/T-<m>`. |
| 사양 변경/새 작업 | 대화에서 초안·독립 검토·등록/갱신을 거친다. CLI 갱신은 `theora goal update <patch.json>`이며 바꿀 부분만 보낸다. 실행 중인 Task가 새 Task를 먼저 기다려야 하면 tell로 기다리라고 하지 않고 `add_deps`로 선행을 건다. 엔진은 선행을 담지 못한 attempt를 끝내고 선행 착륙 뒤 다음 attempt의 prepare부터 시작한다. |

## 4. 사용 확인

- 콘솔 Goal 카드와 `theora status G-<n>`에서 마지막 Goal 검토 Task를 포함한 모든 Task의 `done`을 확인한다. 등록·설계 검토 PASS·닫힘을 완료로 세지 않는다.
- 실제 반영은 Task 상세의 `MERGED_COMMIT`과 upstream을 대조한다. 사용자 checkout이 자동으로 전진하지 못한 경우는 게시 실패와 구별한다.
- `theora log G-<n>/T-<m>`과 `theora usage G-<n>`, 콘솔 상태·로그·사용량을 확인한다. 자격·토큰은 노출하지 않는다.
- 검사 정의 없음은 통과가 아니다. 후보 gate·독립 검토 성공은 실제 사용 확인을 대신하지 않는다.
- 운영 관찰은 새 실행 판본·실제 환경에서 하고 `.theora/evidence/G-<n>/`에 revision·환경·확인 항목·원문·남은 사람 일을 남긴다. **확인·실패·미확인**을 구별한다.
- **콘솔 화면 검수:** 콘솔을 바꾼 Goal이 done이 되면 UI를 새 판본으로 바꾼 뒤 headless Chromium/Edge로 1440×900, 1024×768, 390×844 × 라이트·다크를 캡처한다. [UI 디자인 표준](ui-design-standard.md)과 [UI/UX 원칙](uiux-principles.md)의 검수 항목을 영향 범위에서 확인하고, 확인하지 못한 항목(실제 터치, IME, 보조기기)을 나눠 evidence에 남긴다. 위반은 후속 Goal로 고친다.

## 5. 하지 않는 것

- 토큰·자격 값 읽기/출력·외부 전송, 브라우저 로그인 대행, 비밀을 대화나 증거에 남기는 일.
- 운영 DB·설정·events의 임의 변경, 사용자 작업물·stash·worktree·salvage의 임의 삭제. DB 형식 변경은 백업 뒤 일회성 스크립트로만 한다.
- gate·독립 검토를 건너뛴 직접 병합·main push·force push.
- 답 접수·명령 요청 성공·검사 생략을 구현 완료나 운영 확인 성공으로 보고하는 일.
