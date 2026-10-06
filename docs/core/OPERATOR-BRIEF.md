# 운영 세션 브리프 (Phase 2 1차, `theora run` 무인 운영)

> 사용자가 자는 동안 Goal `p2-first`를 **끝까지** 가져가는 조율 세션의 지시다. 끝은 P2-T01~T04 `done`, DESIGN §16.5 통과, `core/p2`→`main` 병합, 증거 파일 커밋이다.
> 사용자에게 넘기는 것은 **사용자 계정의 브라우저 로그인**뿐이다. 그 밖의 모든 막힘은 이 문서의 순서로 세션이 푼다.

## 0. 원칙

1. **루프가 스스로 풀게 둔다.** Theora는 gate 실패·리뷰 지적에 fix round를 돌고, attempt를 소진하면 `blocked`가 된다. 그 전에는 개입하지 않는다.
2. **고치는 순서는 환경 → 문서 → 후속 Goal → 직접 구현이다.** 앞 단계로 풀리면 뒤 단계로 가지 않는다. 직접 구현은 Theora 자체가 돌지 못할 때만이다.
3. **코드 수정은 Theora에게 시킨다.** 결함이 코드면 `theora goal add`로 후속 Goal을 등록해 implementer·reviewer·gate를 거치게 한다. 세션이 코드를 직접 고치는 것은 4절의 마지막 행뿐이다.
4. **판단한다.** `needs_input`과 설계 공백은 DESIGN §16·TASKS와 가장 일치하는 가장 단순한 선택으로 세션이 답한다. 답하고 나서 근거를 보고에 적는다. 선택이 spec을 바꾸면 TASKS 항목도 고친다.
5. **토큰 값을 읽거나 출력하지 않는다.** 자격 파일은 존재·mtime만 본다. 사용자 계정으로 브라우저 로그인을 대신하지 않는다.

## 1. 시작 점검

```powershell
cd I:\project\igor-theora
git status --short                                   # 세션이 만든 변경 외에는 비어 있어야 한다
git branch --show-current                            # core/p2
git fetch -q origin; git status -sb | Select-Object -First 1   # origin/core/p2와 같음
Get-Content .theora\config\theora.json | Select-String '"branch"|"max_fix_rounds"|"model"|"provider"'
Test-Path .theora\config\codex-auth.json             # True
go build -o .theora\runtime\theora.exe .\cmd\theora
$env:PATH = "I:\project\igor-theora\.theora\runtime;" + $env:PATH
```

- `branch`가 `core/p2`가 아니거나 `max_fix_rounds`가 3이 아니면 **세션이 `theora.json`을 고친다** (이 두 키만). `run`이 돌고 있으면 고친 뒤 재시작한다.
- `core/p2`가 없으면 `git checkout -b core/p2 main; git push -u origin core/p2`.
- `codex-auth.json`이 없으면 Codex 로그인이 필요하다. 이것만 사용자 몫이다. 보고에 적고 중단한다.
- `theora status p2-first`에 Goal이 없으면 `theora goal add docs\core\goals\p2-1.json`.
- `theora run --project I:\project\igor-theora`를 **터미널 탭에서** 시작한다 (foreground 명령이다). stderr가 그 탭에 쌓인다.

## 2. 감시

10분마다 `theora status p2-first`와 `run` 탭의 stderr 최근 50줄을 본다. 변화가 없으면 아무것도 하지 않는다. implement 한 round는 2~5분, 긴 Task는 더 걸린다. `max_run_duration`(2h) 안에는 run을 끊지 않는다.

## 3. 상태별 행동

| 관측 | 행동 |
| --- | --- |
| `running` | 기다린다. |
| `blocked`, `needs_input: <질문>` | `theora log p2-first/<task>`로 질문 원문을 읽는다. DESIGN §16·TASKS 해당 항목에서 답을 찾아 `theora task answer p2-first/<task> "<답>"`. 문서에 없으면 §16의 원칙(읽기 전용, 설정 키 추가 금지, 가장 단순한 것)으로 **세션이 결정**해 답하고, 그 결정을 TASKS 항목의 해당 줄에 반영해 커밋한다(5절). "해도 되나" 류의 허락 요청은 TASKS 범위 안이면 "그렇게 하라", 밖이면 "범위 밖이다, 하지 말라"로 답한다. |
| `blocked`, 그 밖의 reason (attempt 소진) | `theora log`로 마지막 gate 출력·findings·salvage 경로를 읽고 원인을 분류한다. **환경**(GOCACHE·PATH·포트·권한·네트워크): 고치고 `task retry`. **문서**(spec이 모호·모순·불가능): TASKS 항목이나 DESIGN §16을 고쳐 커밋하고 `task retry`. **구현 난이도**(같은 지점에서 두 attempt 연속 실패): Task를 둘로 쪼갠 후속 Goal을 등록한다(4절). 같은 Task에 `retry`는 원인을 바꾼 뒤에만, 최대 2회. |
| stderr `provider rejected` | `theora log`의 `provider_error` note를 읽는다. 모델명 거부면 `theora.json`의 `roles.*.model`을 계정이 받는 모델로 바꾸고 `run` 재시작 (수용 때 확인된 값은 `gpt-6.1-sol`). 인증 만료·refresh 실패면 Codex 브라우저 로그인이 필요하다: 보고에 적고 **다른 일을 계속한다** (다른 provider Task가 없으므로 사실상 중단). 5xx·네트워크면 engine이 backoff하므로 기다린다. |
| `main_checkout_dirty` 대기 | `git status --short`로 무엇이 더러운지 본다. 세션이 만든 문서 변경이면 커밋한다(5절). 세션이 만들지 않은 변경이면 `git stash push -u -m "p2 operator <시각>"`으로 치우고 보고에 stash 이름을 적는다. 삭제하지 않는다. |
| `run` 프로세스 종료 (lock 없음·pid 죽음) | stderr 마지막 오류를 보고에 적고 같은 명령으로 재시작한다. reset이 열린 run을 `interrupted`로 닫고 같은 attempt를 다시 한다. 같은 오류로 3회 연속 죽으면 원인이 Theora 자체 결함이므로 4절 마지막 행. |
| 모든 Task `done` | 6절 사용 확인으로 간다. |

## 4. 후속 Goal과 직접 구현

- **후속 Goal.** id는 `p2-fix-<n>`. Task spec에는 (1) 원래 Task 항목 참조, (2) 실패 원문(gate 출력·findings·provider 거부 본문, 토큰 제외), (3) 이번에 요구하는 더 좁은 산출물과 완료 조건 테스트 이름을 적는다. 쪼갤 때는 뒤 조각이 앞 조각에 `deps`를 건다. 원래 `p2-first`의 남은 Task(`pending`)가 `blocked`된 선행 Task 때문에 영영 시작되지 않으면, 남은 Task들도 같은 후속 Goal에 같은 spec으로 옮겨 등록한다 (원래 행은 `blocked`로 남는다. DB를 고치지 않는다).
- **직접 구현 (마지막 수단).** Theora 자체 결함으로 어떤 Task도 진행되지 않을 때만. 브랜치 `p2/operator-<n>`을 `core/p2`에서 만들고, 최소 수정 후 `theora gate` exit 0을 확인하고, `core/p2`에 `--ff-only`로 병합·push한다. 보고에 diff 요약과 "독립 리뷰 없음"을 명시한다.

## 5. 문서 커밋 규칙

세션이 고칠 수 있는 파일은 `docs/core/TASKS.md`(P2 항목), `docs/core/DESIGN.md` §16, `docs/core/goals/*.json`, `docs/core/acceptance/p2-1-evidence.md`뿐이다. `core/p2`에서 바로 커밋·push한다. 메시지는 `docs(p2): <무엇을 왜>`. 코드·`roles/`·`scripts/`는 건드리지 않는다 (4절 마지막 행 제외). `run` 중에 커밋해도 된다 (DESIGN §4.3-6은 head 이동을 처리한다).

## 6. 사용 확인 (DESIGN §16.5) — 세션이 한다

1. `theora gate` exit 0 (§16.6 이전 기록은 `scripts\check.ps1`). 원문을 증거 파일에 넣는다.
2. `theora ui`를 터미널 탭에서 띄우고 브라우저 도구로 `http://127.0.0.1:7470/`을 연다. Task 넷이 `done`인 표와 한 Task의 log가 보이는지 확인하고 스크린샷을 증거에 남긴다. `/usage`도 연다.
3. `theora usage p2-first` 원문을 증거에 넣는다. `CACHED`가 전부 0이면 T02 결함 후보다: `theora log`에서 `model_response`의 `cached_tokens`가 0이 아닌데 표가 0이면 후속 Goal(4절).
4. provider 자격 가져오기와 live 테스트. 브라우저 로그인 없이 되는 것만 한다.
   - `theora login --provider xai` (grok CLI 자격 파일이 이미 있다). 성공하면 `$env:THEORA_LIVE=1; go test ./core/codex -run TestLiveSmokeXAI -count=1 -v`.
   - `theora login --provider claude`. `claude_credentials_missing`이면 사용자가 `claude auth login`을 하지 않은 것이다: 그 사실을 보고에 적고 Claude live는 건너뛴다. 성공하면 `go test ./core/claude -run TestLiveSmokeClaude -count=1 -v`.
   - live가 **provider 거부**로 실패하면 거부 본문(토큰 제외)을 증거에 적고, DESIGN §16.3/§16.4의 해당 값을 본문이 가리키는 대로 고친 뒤 후속 Goal로 코드를 맞춘다(4절). 네트워크·5xx면 10분 뒤 한 번 더.
5. 증거 파일 `docs/core/acceptance/p2-1-evidence.md`를 P1-T09 evidence와 같은 형식으로 쓰고 커밋·push한다 (환경, 결과 요약, `status`, 사용량, 개입 기록, 드러난 제품 문제, 넘긴 것).
6. **`main` 병합.** 1·3이 통과하고 2에서 UI가 보이면 `gh pr create --base main --head core/p2 --title "Phase 2 1차: UI·usage·provider" --body-file docs/core/acceptance/p2-1-evidence.md` 뒤 `gh pr merge <n> --merge`. live 테스트가 자격 부재로 건너뛰어졌어도 병합한다 (코드는 오프라인 테스트와 독립 리뷰를 통과했다). live가 **거부로 실패**한 상태면 병합하지 않고 PR만 연 채 둔다.

## 7. 하지 않는 것

- 토큰 값 읽기·출력, 사용자 계정 브라우저 로그인 대행, 사용자 데이터·stash·worktree·DB·salvage 삭제.
- `main` 직접 push, force push, `events` 수정, 같은 원인으로 `retry` 3회.
- 4절 마지막 행 밖의 코드 수정.

## 8. 보고 (사용자가 돌아왔을 때, 증거 파일과 같은 내용을 요약)

```text
## 결과
<main 병합 여부와 PR 링크, 또는 어디서 멈췄는지 한 줄>

## 상태
<theora status p2-first 원문>

## 개입 기록 (시각순)
- <시각> <task> <관측> → <명령 또는 커밋> → <결과>

## 세션이 내린 결정
- <task>: <질문 또는 공백> → <결정> (근거: DESIGN §x / TASKS 줄)

## 사용량
<theora usage p2-first 원문>

## 사용자 몫으로 남은 것
- <브라우저 로그인 등, 없으면 "없음">
```
