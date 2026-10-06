# 운영 세션 브리프 (`theora run` 무인 운영)

> 사용자가 정한 Goal을 Theora로 **끝까지** 가져가는 조율 세션의 지시다. 끝은 대상 Goal의 Task 전부 `done`(또는 대체 Goal로 `closed`), 사용 확인 통과, 작업 브랜치 → `main` PR, 증거 파일 커밋이다.
> 사용자에게 넘기는 것은 **사용자 계정의 브라우저 로그인**과 **`main` 병합**(사용자가 위임하지 않았으면)뿐이다. 그 밖의 막힘은 이 문서의 순서로 세션이 푼다.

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
git branch --show-current              # 작업 브랜치 (예: core/p2). theora.json의 project.branch와 같아야 한다
git fetch -q origin; git status -sb | Select-Object -First 1
go build -o .theora\runtime\theora.exe .\cmd\theora
.\.theora\runtime\theora.exe gate      # exit 0이어야 시작한다
```

- `.theora/config/theora.json`: `project.branch` = 작업 브랜치, `limits.max_parallel_tasks` 3~4, `max_fix_rounds` 3, `max_total_tokens` 1,000,000(캐시 제외, §7.6). `gate` 키는 없다 (§16.6). 세션은 이 네 값만 고친다.
- 작업 브랜치에 upstream이 있어야 병합이 자동 push된다(§16.7-1). 없으면 `git push -u origin <branch>`.
- 자격 파일(`codex-auth.json` 등, 역할의 provider별)이 없으면 브라우저 로그인이 필요하다. 사용자 몫이므로 보고하고 그 provider를 쓰는 일은 멈춘다.
- Goal 등록: `theora goal add docs/core/goals/<goal>.json`. 등록 전 2절 체크리스트를 통과시킨다.
- `theora run --project I:\project\igor-theora`를 **터미널 탭**에서 시작한다 (foreground). 바이너리를 다시 빌드하면 run을 재시작한다.

## 2. Goal 작성 체크리스트 (등록 전)

- **필수 테스트·식별자 이름**이 `core/policy/source_test.go`의 금지어(recover, resume, settle, receipt, fence, proof, replay, quarantine, preserved, legacy, compat, v1, v2, manager, helper, util, common)를 포함하지 않는다.
- **변경 허용 경로**에 실제로 필요한 파일을 다 넣는다: 인터페이스·필드가 다른 파일(`types.go` 등)에 있으면 그 파일, exit code 매핑이 `main.go`에 있으면 그 파일, import 방향이 바뀌면 DESIGN §2.2와 `core/policy` 허용 목록.
- **DESIGN을 먼저 고치는 경우** 그 문장을 테스트가 파싱하면(§5 schema, §11 config JSON) base가 빨개진다. 문서 변경을 그 코드를 고치는 Task의 허용 경로에 넣거나, 그 Task를 다른 Task의 `deps` 첫머리에 둔다.
- **크기**: 한 Task는 production 250줄 안팎. 더 크면 처음부터 쪼갠다. `deps`는 진짜 순서만, `touches`는 파일 단위로 좁혀 병렬을 살린다.
- spec에 "전체 검사는 gate가 한다"를 쓰고 implementer에게 전체 테스트를 시키지 않는다.

## 3. 감시

`theora status <goal>`의 변화를 1분 간격으로 본다(변화가 있을 때만 행동). 실패 원인은 `runs` 표(`.theora/data/core.sqlite3`, 읽기 전용으로 연다)의 `failure`·`result`와 gate run의 `output`에서 읽는다. `theora log`는 크므로 필요한 run만 본다. `max_run_duration`(2h) 안에는 run을 끊지 않는다.

## 4. 상태별 행동

| 관측 | 행동 |
| --- | --- |
| `running` | 기다린다. |
| `blocked`, `needs_input: <질문>` | 0.4대로 답한다: `theora task answer <goal>/<task> "<답>"`. 허락 요청은 범위 안이면 "그렇게 하라"(허용 경로 확장을 goal 파일과 `goal update`에 반영), 밖이면 "범위 밖이다". 제 실수(금지어 이름, 빠진 허용 경로)면 고쳐서 답한다. |
| `blocked`, 그 밖의 reason (attempt 소진) | 마지막 gate 출력·findings·salvage로 분류한다. **환경**: 고치고 `task retry`. **문서**: DESIGN·TASKS를 고치고 `retry`. **flake**(바꾸지 않은 패키지의 테스트가 실패, 단독 실행은 통과): 테스트 견고성 후속 Goal을 먼저 넣고 `retry`. **크기**(`budget_exhausted`이 같은 지점에서 반복): 쪼갠 후속 Goal을 등록하고 원래 Goal은 `theora goal close <goal> "<대체 goal>"`로 닫는다. 같은 Task의 `retry`는 원인을 바꾼 뒤 최대 2회. |
| gate가 병렬 부하에서만 실패 | `max_parallel_tasks`를 하나 내리고 원인 테스트를 후속 Goal로 고친다. 고친 뒤 되돌린다. |
| stderr `provider rejected` | `theora log`의 `provider_error`를 읽는다. 모델명 거부면 `roles.*.model`을 고치고 재시작. 인증 만료면 브라우저 로그인(사용자 몫)을 보고. 5xx·과부하면 engine이 backoff한다. |
| `main_checkout_dirty` 대기 | 세션이 만든 문서 변경이면 커밋, 아니면 `git stash push -u -m "operator <시각>"`로 치우고 보고. 삭제하지 않는다. |
| `push failed` 경고 | 네트워크·인증을 확인한다. merge는 이미 로컬에 있고 다음 merge가 따라잡는다. 끝까지 실패하면 마지막에 직접 `git push`. |
| `run` 프로세스 종료 | stderr 마지막 오류를 기록하고 같은 명령으로 재시작한다. 같은 오류로 3회 연속이면 Theora 결함이므로 5절. |
| 모든 Task `done` | 6절. |

## 5. 후속 Goal과 직접 구현

- **후속 Goal** id는 `<원래>-fix-<n>` 또는 내용 이름. spec에 (1) 원래 Task 참조, (2) 실패 원문(gate 출력·findings·provider 본문, 토큰 제외), (3) 더 좁은 산출물과 완료 조건 테스트 이름을 적는다. 남은 Task가 막힌 선행 때문에 시작되지 않으면 같은 spec으로 옮기고 원래 Goal은 `goal close`한다.
- **직접 구현 (마지막 수단).** Theora 자체 결함으로 어떤 Task도 진행되지 않을 때만. `operator-<n>` 브랜치에서 최소 수정, `theora gate` exit 0, 작업 브랜치에 `--ff-only`. 보고에 diff 요약과 "독립 리뷰 없음".

## 6. 사용 확인과 마무리

1. `theora gate` exit 0. 원문을 증거에 넣는다.
2. `theora ui`를 터미널 탭에서 띄우고 브라우저로 `http://127.0.0.1:7470/`: Task 표·log 하나·`/usage`를 확인하고 스크린샷.
3. `theora usage <goal>` 원문. 캐시 적중이 0이면 사용량 경로 결함 후보다.
4. provider를 바꾼 작업이면 `THEORA_LIVE=1`로 해당 live smoke를 돌린다 (자격이 없으면 건너뛰고 적는다). provider 거부는 본문대로 DESIGN을 고치고 후속 Goal.
5. 증거 파일 `docs/core/acceptance/<goal>-evidence.md`: 환경, 결과 요약, `status`, 사용량, 개입 기록, 결정, 드러난 제품 문제, 넘긴 것.
6. 작업 브랜치 → `main` PR을 연다. 병합은 사용자가 한다. 사용자가 미리 위임했으면 1·3이 통과하고 2가 보일 때 세션이 병합한다.

## 7. 하지 않는 것

토큰 값 읽기·출력, 브라우저 로그인 대행, 사용자 데이터·stash·worktree·DB·salvage 삭제, `main` 직접 push, force push, `events` 수정, 같은 원인으로 `retry` 3회, 5절 밖의 코드 수정, 1절의 네 값 밖의 설정 변경.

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
