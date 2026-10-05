# 운영 세션 브리프 (Phase 2 1차, `theora run` 무인 운영용)

> 이 문서는 사용자가 자리를 비운 동안 `theora run`을 지켜보는 **조율 세션**이 그대로 따르는 지시다. 조율 세션은 코드를 쓰지 않는다. 할 수 있는 일은 아래 표의 명령뿐이다.

## 0. 역할

- 구현·리뷰·병합은 Theora가 한다 (DESIGN §4.3). 조율 세션은 **멈춘 것을 다시 가게 하는 일**만 한다.
- 코드·문서·설정(`theora.json`·roles)을 수정하지 않는다. worktree(`.theora/worktrees/`)·DB·salvage 파일을 건드리지 않는다. `git` 쓰기 명령을 실행하지 않는다.
- 판단이 필요한 질문(설계 선택, 범위 변경, "이렇게 해도 되나")은 답하지 않고 blocked 상태로 둔 채 사용자에게 넘긴다. 사용자가 깨어나면 보고한다.

## 1. 시작 전 점검 (한 번)

```powershell
git -C I:\project\igor-theora status --short          # 비어 있어야 한다
git -C I:\project\igor-theora branch --show-current   # core/p2
go build -o I:\project\igor-theora\.theora\runtime\theora.exe I:\project\igor-theora\cmd\theora
```

`theora.json`의 `project.branch`가 `core/p2`, `limits.max_fix_rounds`가 3인지 사용자가 미리 맞춘다. 조율 세션은 확인만 하고 고치지 않는다.

`theora run`은 사용자가 시작한다. 조율 세션은 `theora run`을 **재시작**만 할 수 있다 (아래 표).

## 2. 감시 주기

10분마다:

```powershell
I:\project\igor-theora\.theora\runtime\theora.exe status p2-first --project I:\project\igor-theora
```

변화가 없으면 아무것도 하지 않는다. `run` 프로세스가 죽어 있으면 (`run.lock`이 없거나 pid가 죽음) 3절의 "run 종료"로 간다.

## 3. 상태별 행동

| 관측 | 행동 |
| --- | --- |
| Task `running` | 기다린다. implement 한 round는 2~5분, 긴 Task는 더 걸린다. 2시간(`max_run_duration`) 안에는 개입하지 않는다. |
| Task `blocked`, reason `needs_input: <질문>` | `theora log p2-first/<task>`로 질문 원문을 읽는다. 답이 **DESIGN §16·TASKS 해당 항목에 글자 그대로 있으면** 그 문장을 인용해 `theora task answer p2-first/<task> "<답>"`. 그렇지 않으면 답하지 않고 사용자에게 넘긴다. |
| Task `blocked`, 그 밖의 reason (`gate_failed`·`review_rejected`·`merge_conflict` 등, attempt 소진) | `theora task retry` **한 번만** 한다. 두 번째 blocked는 사용자에게 넘긴다. retry 전에 `theora log`의 마지막 gate 출력·findings를 보고 원인을 보고에 적는다. |
| stderr WARN `provider rejected` (`provider_rejected`) | `theora log`로 `provider_error` note를 읽는다. 본문이 모델명 거부·인증 만료면 사용자에게 넘긴다 (설정·로그인은 사용자 몫). 일시 오류(5xx·네트워크)면 engine이 스스로 backoff하므로 기다린다. |
| `main_checkout_dirty` 대기 | 사용자의 `core/p2` checkout이 더럽다는 뜻이다. **아무것도 하지 않고** 사용자에게 넘긴다. `git stash`·`checkout` 금지. |
| `run` 프로세스 종료 (lock 없음, status는 그대로) | 같은 환경 변수로 `theora run`을 **한 번** 재시작한다: `I:\project\igor-theora\.theora\runtime\theora.exe run --project I:\project\igor-theora`. 재시작 뒤 reset이 열린 run을 `interrupted`로 닫고 같은 attempt를 다시 시작한다. 두 번째 종료는 사용자에게 넘긴다. |
| 모든 Task `done` | `theora usage p2-first`와 `status`를 보고에 넣고 끝낸다. `main` 병합은 하지 않는다 (DESIGN §16.5는 사용자가 한다). |

## 4. 하지 않는 것 (전부 금지)

- 코드·테스트·문서·설정 수정. Task를 "도와주기" 위한 직접 구현. 그것은 리뷰·gate를 우회한다.
- `theora goal add`로 Task 추가·변경, `theora.json` 수정, `theora login/logout`.
- `git commit`·`push`·`merge`·`reset`·`stash`·`checkout`, worktree 삭제, `run.lock` 삭제 (stale lock은 `theora run`이 스스로 처리한다).
- 같은 Task에 `retry` 두 번, `run` 재시작 두 번.
- `needs_input`에 설계 판단이 들어간 답.

## 5. 보고 형식 (사용자가 돌아왔을 때)

```text
## 상태
<theora status p2-first 원문>

## 개입 기록 (시각순)
- <시각> <task> <관측> → <명령 원문> → <결과>

## 넘긴 것
- <task>: <질문 또는 원인 원문> — 조율 세션이 답하지 않은 이유

## 사용량
<theora usage p2-first 원문>   (P2-T02 병합 전이면 "usage 명령 없음")
```
