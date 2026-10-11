# 운영 세션 브리프 (`theora run` 무인 운영)

> 사용자가 정한 Goal을 Theora로 **끝까지** 가져가는 조율 세션의 지시다. 끝은 대상 Goal의 `landed`(또는 대체 Goal로 `closed`)와 사용 확인·증거 기록이다. Task 전부 `done`은 착륙 대기(`landing`)이지 main 병합 완료가 아니다.
> 사용자에게 넘기는 것은 **사용자 계정의 브라우저 로그인**과 설계 승인·착륙 fix 한도에 도달한 판단이다. main 착륙은 엔진 몫이다. 그 밖의 막힘은 이 문서의 순서로 세션이 푼다.

## 0. 원칙

1. **루프가 스스로 풀게 둔다.** Theora는 gate 실패·리뷰 지적에 fix round를 돌고, 변경 없는 fix round는 gate·review를 다시 탄다(DESIGN §16.7-2). attempt를 소진해 `blocked`가 되기 전에는 개입하지 않는다.
2. **고치는 순서는 환경 → 문서 → 후속 Goal → 직접 구현이다.** 앞 단계로 풀리면 뒤로 가지 않는다. 직접 구현은 Theora 자체가 돌지 못할 때만이다.
3. **코드 수정은 Theora에게 시킨다.** 결함이 코드면 후속 Goal로 implementer·reviewer·gate를 거치게 한다.
4. **판단한다.** `needs_input`과 설계 공백은 DESIGN·TASKS와 가장 일치하는 가장 단순한 선택으로 세션이 답하고, 근거를 보고에 적는다. 결정이 spec을 바꾸면 goal 파일을 고치고 `theora goal update`로 등록본에도 반영한다(§16.7-3). 같은 질문을 다시 받지 않으려면 등록본이 바뀌어야 한다.
5. **토큰 값을 읽거나 출력하지 않는다.** 자격 파일은 존재·mtime만 본다. 브라우저 로그인을 대신하지 않는다.
6. **검사는 직접 돌린 원문만 적는다.** 문서·goal을 push하기 전에도 `theora gate`를 돌린다 (DESIGN §5·§11의 블록은 테스트가 파싱한다).

## 1. 시작 점검

```powershell
cd I:\project\igor-theora
git status --short                     # 세션이 만든 변경 외에는 비어 있어야 한다
git branch --show-current              # main. theora.json의 project.branch와 같아야 한다
git fetch -q origin; git status -sb | Select-Object -First 1
go build -o .theora\runtime\theora.exe .\cmd\theora
.\.theora\runtime\theora.exe gate      # exit 0이어야 시작한다
```

- `.theora/config/theora.json`: `project.branch` = 착륙 대상 `main` (`release_branch`는 삭제), `limits.max_parallel_tasks` 3~4, `max_fix_rounds` 3, `max_total_tokens` 1,000,000(캐시 제외, §7.6). `gate` 키는 없다 (§16.6). 세션은 이 네 값만 고친다.
- 엔진은 git 자동 정리를 끈다. pack 수가 50을 넘거나 한 달에 한 번, 엔진을 멈춘 동안 `git gc`를 실행한다.
- main에 upstream이 있고 `gh auth status`가 exit 0이어야 시작한다. 엔진은 Task 병합을 `goal/<goal>`에 push한다 (Goal upstream은 만들지 않는다). `core/p2`는 전환 뒤에도 이력으로 남긴다.
- 자격 파일(`codex-auth.json` 등, 역할의 provider별)이 없으면 브라우저 로그인이 필요하다. 사용자 몫이므로 보고하고 그 provider를 쓰는 일은 멈춘다.
- Goal 등록: 사용자와 정해 리뷰·승인받은 설계를 `docs/design/<goal-id>.md` 하나로 쓰고 Goal JSON의 선택 `design`(Markdown, 최대 256 KiB)에 넣어 `theora goal add <goal.json>` 또는 콘솔 `/goal/add`로 등록한다. 로컬 Goal 카드가 정본이며 issue는 사본이다. 설계 파일은 Goal 브랜치의 commit으로 같은 draft PR에 들어간다 (별도 설계 PR 없음). 등록 전 2절 체크리스트를 통과시킨다.
- `theora run --project I:\project\igor-theora`를 **터미널 탭**에서 시작한다 (foreground). 바이너리를 다시 빌드하면 run을 재시작한다.

## 2. Goal 작성 체크리스트 (등록 전)

- **필수 테스트·식별자 이름**이 `core/policy/source_test.go`의 금지어(recover, resume, settle, receipt, fence, proof, replay, quarantine, preserved, legacy, compat, v1, v2, manager, helper, util, common)를 포함하지 않는다.
- **변경 허용 경로**는 Task의 `allowed`에 목록으로 적는다. 설계 파일의 Task 단락이 같은 목록을 적는다. 실제로 필요한 파일을 다 넣는다: 인터페이스·필드가 다른 파일(`types.go` 등)에 있으면 그 파일, exit code 매핑이 `main.go`에 있으면 그 파일, import 방향이 바뀌면 DESIGN §2.2와 `core/policy` 허용 목록. 계약 변경으로 깨질 기존 테스트의 준비 부분과 같은 디렉터리의 원인 수정·딸린 선언은 DESIGN §3.5가 덮으므로 미리 나열하지 않는다.
- **DESIGN을 먼저 고치는 경우** 그 문장을 테스트가 파싱하면(§5 schema, §11 config JSON) base가 빨개진다. 문서 변경을 그 코드를 고치는 Task의 허용 경로에 넣거나, 그 Task를 다른 Task의 `deps` 첫머리에 둔다.
- **크기**: 한 Task는 production 250줄 안팎. 더 크면 처음부터 쪼갠다. `deps`는 진짜 순서만, `touches`는 파일 단위로 좁혀 병렬을 살린다.
- **touches**에는 그 Task가 확실히 바꾸는 파일·디렉터리만 넣는다. 상한 갱신(`theora.budget.json`), 설계 문서의 대응 문장처럼 부수적으로 생길 수 있는 변경은 허용 경로에는 적되 touches에 넣지 않는다. 같은 파일을 동시에 고치게 되면 DESIGN §17.32의 충돌 round가 푼다. "DESIGN §3.1 상한 기록"을 허용 경로에 적지 않는다.
- spec에 "전체 검사는 gate가 한다"를 쓰고 implementer에게 전체 테스트를 시키지 않는다.
- spec이 **읽을 DESIGN 절 번호**를 적는다 (예: "§17.3과 §7.3의 tool 표"). 절을 가리키지 않으면 implementer가 995줄 전체(약 10만 자)를 읽는다 (DESIGN §12).

## 3. 감시

Maestro가 한다. 사람은 `theora status`의 `MAESTRO` 절과 UI `/run`을 본다. 진행 중 attempt는 끊지 않는다.

## 4. 상태별 행동

Maestro가 질문 답변·retry·Goal 갱신·후속 Goal 등록과 닫기를 한다. engine은 재빌드하고 감독 부모는 자식의 실패·교체를 처리한다. 사람은 `MAESTRO` 절의 `escalate`·`limit reached`와 `/run`을 보고 `theora task tell <goal>/<task> "<지시>"`로 말한다. 브라우저 로그인·설정 변경·사용자 checkout 정리는 사람이 한다. `부모 바이너리 revision ≠ head`면 사람이 `run` 부모를 재시작한다.

## 5. 후속 Goal

Maestro가 한다. 사람은 `MAESTRO` 절과 `/run`을 보고 `task tell`로 지시한다. 모든 Task가 `done`이면 사람은 6절의 사용 확인과 마무리를 한다.

## 6. 사용 확인과 마무리

> Goal마다 `goal/<goal>` → main draft PR 하나가 있다. Task는 gate·독립 리뷰 뒤 Goal 브랜치에 병합된다. Task가 모두 done이면 엔진 착륙 worker가 한 번에 하나씩 main 동기화 → head gate → 필요한 Goal 리뷰 → 검증된 head의 force 없는 ff push로 main에 착륙시킨다 ([p2-goal-branch §4](../design/p2-goal-branch.md)). 2~5는 사람의 주기 확인이며 착륙 조건이 아니다. 이 Goal 자체만 전환 전 core/p2 → release로 구현한다.

1. `theora gate` exit 0. 원문을 증거에 넣는다.
2. `theora ui`를 터미널 탭에서 띄우고 브라우저로 `http://127.0.0.1:7470/`: Task 표·log 하나·`/usage`를 확인하고 스크린샷.
3. `theora usage <goal>` 원문. 캐시 적중이 0이면 사용량 경로 결함 후보다.
4. provider를 바꾼 작업이면 `THEORA_LIVE=1`로 해당 live smoke를 돌린다 (자격이 없으면 건너뛰고 적는다). provider 거부는 본문대로 DESIGN을 고치고 후속 Goal.
5. 증거 파일 `docs/core/acceptance/<goal>-evidence.md`: 환경, 결과 요약, `status`, 사용량, 개입 기록, 결정, 드러난 제품 문제, 넘긴 것.
6. 콘솔 Goal 카드의 sync·gate·review·merge 단계, PR·issue 링크와 `theora status`의 LANDING 절을 확인한다. 착륙 완료는 Goal `landed`로 확인한다.
7. **새 컨텍스트의 reviewer**가 [REVIEW-PROTOCOL](REVIEW-PROTOCOL.md)대로 리뷰한다. 리뷰 독립성은 계정이 아니라 컨텍스트다. 동기화 충돌·gate 실패·리뷰 지적은 엔진이 같은 Goal의 sync·fix Task로 풀고 다시 착륙한다. 다른 Goal은 계속 진행한다. fix 한도(3) 도달은 사람이 확인한다.
8. 사용자의 병합 **상시 위임**(2026-10-07 결정)은 유지한다. Goal publication·Task 병합·main 착륙은 엔진 몫이다. 사람이 직접 main에 push하거나 PR을 먼저 병합하여 gate·리뷰를 우회하지 않는다. 엔진이 막히면 상태와 원인을 8절에 적는다.

## 7. 하지 않는 것

토큰 값 읽기·출력, 브라우저 로그인 대행, 사용자 데이터·stash·worktree·DB·salvage 삭제, `main` 직접 push(6절 착륙 worker의 검증된 head ff push만 예외), force push, `events` 수정, 같은 원인으로 `retry` 3회, 5절 밖의 코드 수정, 1절의 네 값 밖의 설정 변경.

## 8. 보고 (사용자가 돌아왔을 때)

```text
## 결과
<PR 링크와 병합 여부, 또는 어디서 멈췄는지 한 줄>
## 상태
<theora status 원문>
## 개입 기록 (시각순)
- <시각> <task> <관측> → <명령 또는 커밋> → <결과>
## 세션이 내린 결정
- <task>: <질문 또는 공백> → <결정> (근거)
## 사용량
<theora usage 원문>
## 사용자 몫으로 남은 것
- <브라우저 로그인·병합 등, 없으면 "없음">
```
