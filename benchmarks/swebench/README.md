# Theora SWE-bench 실행 준비

리뷰 개선이 포함된 Theora 바이너리를 지정해 **고정한 문제를 풀고, 최종 패치를 공식 평가기로 채점**한다. Theora 엔진·리뷰 코드는 바꾸지 않는다. 첫 대상은 순수 Python 문제인 `sympy__sympy-20590`이며, 같은 준비 폴더를 여러 실험에 재사용해 비교한다.

준비·패치 추출·결과 집계의 Python 테스트, 고정된 공식 평가기 설치와 CLI, 실제 1문제·20문제 데이터 준비 및 공식 데이터 로더를 검증했다. 실제 Docker + Theora + 제공자 실행은 아직 검증하지 않았다. 첫 문제는 이 연결과 worktree의 Python import 경로를 확인하는 스모크 실행이다.

## 필요한 것

- Python 3.10 이상. 도구 자체의 테스트는 Python 3.12에서 실행했다.
- Linux 컨테이너를 실행하는 Docker. Windows에서는 Docker Desktop + WSL 2.
- Theora를 빌드할 Go 1.26 이상과 Git. 실행 시 컨테이너에는 Go가 필요 없다.
- 선택한 구현·리뷰 모델의 Theora 인증 파일과 공통 설정.
- Docker 이미지 저장공간. 공식 안내는 여유 120GB 이상, RAM 16GB 이상을 권장한다. 처음에는 문제를 순차 실행한다.

`prepare`, `images`, `build`, `doctor`는 모델을 호출하지 않는다. `run`부터 설정한 제공자 사용량이 발생한다. `evaluate`는 로컬 Docker에서 공식 테스트만 실행한다.

## 1. 지금 준비하기

저장소 루트의 PowerShell 예시다. Linux/macOS에서는 venv의 `bin/python`을 사용하면 된다.

```powershell
python -m venv .theora/swebench-venv
$BenchPython = (Resolve-Path .theora/swebench-venv/Scripts/python.exe).Path
& $BenchPython -m pip install -r benchmarks/swebench/requirements.txt

& $BenchPython benchmarks/swebench/bench.py prepare `
  --out .theora/swebench/smoke `
  --revision 78f471bf655a3137b2e8a75af1501690ec009ec3 `
  --instances sympy__sympy-20590

& $BenchPython benchmarks/swebench/bench.py images `
  --prepared .theora/swebench/smoke
```

예시의 revision은 실제로 확인한 Verified 500문제 데이터셋이다. 준비 시 Hugging Face 데이터셋의 정확한 commit SHA를 확인한 뒤 그 revision을 내려받는다. `manifest.json`은 고정한 문제 목록과 풀이에 필요한 필드만, `eval-dataset.jsonl`은 공식 채점용 원본 행 전체를 담는다. 후자에는 정답·평가용 정보가 있으므로 풀이 컨테이너에 복사하지 않는다.

`images`는 공식 이미지를 digest로 고정하고 풀이 전용 이미지를 미리 만든다. `solver-images.json`에 기록한 공식 digest를 이후 실행에서도 재사용하므로 `latest` 태그가 바뀌어도 비교 환경이 달라지지 않는다. 첫 문제의 공식 이미지에 있는 Git 2.34는 Theora의 최소 요구 버전 2.36보다 낮다. 별도 빌드 단계에서 체크섬을 검증한 Git 2.56.0을 만들고 최종 이미지에 Git만 추가한다. Conda 활성화 뒤에도 이 Git이 먼저 선택되게 한다. 이미지별 첫 빌드에는 다운로드와 컴파일 시간이 필요하며, 이후 같은 Dockerfile과 공식 digest의 결과를 재사용한다. 공식 채점에는 원래 공식 이미지 digest를 쓴다.

이미 만든 풀이 이미지가 남아 있으면 `images`를 다시 실행해도 그대로 둔다. `run`은 준비 때 기록한 풀이 이미지 ID만 사용하며, 그 이미지가 없으면 조용히 다시 만들지 않고 `images`를 다시 요구한다.

기존 출력 폴더는 덮어쓰지 않는다. 문제 목록을 바꾸려면 새 `--out` 경로를 사용한다. 이전 데이터셋 revision으로 준비하려면 `--revision <SHA>`를 추가한다.

20문제 비교 세트는 같은 방식으로 미리 고정할 수 있다. 문제 선택은 입력 순서와 무관한 고정 seed를 사용한다.

```powershell
& $BenchPython benchmarks/swebench/bench.py prepare `
  --out .theora/swebench/pilot20 `
  --revision 78f471bf655a3137b2e8a75af1501690ec009ec3 `
  --count 20 --seed 17

& $BenchPython benchmarks/swebench/bench.py images `
  --prepared .theora/swebench/pilot20
```

## 2. 리뷰 개선 후 새 바이너리 만들기

**`--source`는 리뷰 개선 커밋이 포함된 checkout이어야 한다.** Windows용 `.exe`를 컨테이너에 넣지 않고, 같은 소스에서 Linux amd64 바이너리를 만든다. Go의 `GOOS`, `GOARCH`, `CGO_ENABLED`는 빌드 자식 프로세스에만 적용한다.

```powershell
& $BenchPython benchmarks/swebench/bench.py build `
  --source . --out .theora/swebench/bin/theora

$TheoraSettings = Join-Path $env:USERPROFILE '.theora/config/theora.json'
$BenchAuthDir = Join-Path (Get-Location) '.theora/swebench/auth'
```

`--settings`는 프로젝트의 `project` 설정 파일이 아니라, **roles가 있는 공통 설정 파일**이다. 실험에서 사용하는 각 역할의 provider·model을 명시한다. 두 실험을 비교할 때는 모델·추론 설정·한도를 고정한다. 다른 설정을 시험하려면 별도 JSON 사본을 지정한다.

**`$BenchAuthDir`에는 미리 벤치 전용 인증을 준비해야 한다.** 운영 중인 `~/.theora/config`는 인증 입력으로 거부한다. API 키 방식은 벤치용 키를 담은 Theora 제공자 인증 파일을 이 폴더에 둔다. OAuth 방식은 별도 로그인으로 얻은 벤치 전용 세션을 사용한다. 예를 들어 별도 OS 사용자 프로필에서 Theora에 로그인한 뒤, 그 세션을 사용하는 Theora를 종료하고 해당 제공자의 인증 파일을 이 폴더로 옮긴다. 기존 운영 OAuth 파일을 단순 복사해 두 프로그램에서 함께 쓰면 refresh-token 회전 때문에 한쪽의 로그인이 무효화될 수 있다. 로그인과 인증 파일 준비는 사용자 환경에서 수행한다.

도구는 인증 내용을 출력하지 않는다. 제공자 `*-auth.json`·`*-auth-<번호>.json`, 계정 순서 `accounts.json`, 선택적 `judge.json`만 사용하며 인증은 결과 폴더에 저장하지 않는다. 실행 중에는 전용 인증 폴더의 독점 잠금을 유지한다. 컨테이너에서 갱신한 인증을 이 전용 폴더에 안전하게 돌려놓은 뒤 컨테이너를 삭제하고, 다음 문제는 갱신된 인증을 사용한다. 인증 회수에 실패하면 후속 풀이를 중단하고 해당 컨테이너와 잠금을 보존한다.

설정과 전용 인증이 준비되면 사전 점검한다.

```powershell
& $BenchPython benchmarks/swebench/bench.py doctor `
  --theora .theora/swebench/bin/theora `
  --settings $TheoraSettings `
  --auth-dir $BenchAuthDir
```

남아 있는 `.benchmark-lock.json`은 회수하지 못한 컨테이너 이름을 기록한다. 해당 컨테이너와 인증 상태를 확인하기 전에는 잠금을 지우거나 같은 세션으로 새 실험을 시작하지 않는다.

실제 실행 설정은 역할·한도를 유지하면서 Python/pytest와 읽기용 Git 명령을 허용하고, 무관한 정기 회고만 끈다. 적용된 값은 결과의 `effective-settings.json`으로 확인한다. Jev를 사용하는 설정과 인증이 포함되면 그 사용량도 별도 기록된다.

## 3. 한 문제 실행하고 채점하기

```powershell
& $BenchPython benchmarks/swebench/bench.py run `
  --prepared .theora/swebench/smoke `
  --out .theora/swebench/after-review `
  --label theora-after-review `
  --theora .theora/swebench/bin/theora `
  --settings $TheoraSettings `
  --auth-dir $BenchAuthDir `
  --timeout 1800 --evaluate
```

`--timeout`은 컨테이너 안의 준비·구현·리뷰·재작업을 포함한 문제별 풀이 시간 한도(초)다. 이미지 다운로드·빌드 시간은 이 한도 밖이며 호스트에는 결과 수집용 여유 시간이 추가로 있다. 이 값은 달러 비용 상한이 아니다. 토큰·재시도 설정은 지정한 Theora 설정을 따른다.

각 문제는 공식 이미지 digest와 풀이 이미지 ID를 기록하고 별도 컨테이너에서 실행한다. `images`를 생략했으면 `run`이 먼저 선택한 모든 문제의 이미지를 준비한 뒤 모델을 호출한다. 이미 `solver-images.json`이 있으면 `run`은 이미지를 다시 만들지 않으며, 기록된 풀이 이미지가 사라졌으면 중단하고 `images` 재실행을 요구한다. 호스트 포트나 저장소를 마운트하지 않는다. 결과는 허용된 일반 파일만 회수하며 심볼릭 링크를 거부한다. 인증 회수가 성공한 종료에서는 해당 도구가 생성한 컨테이너만 제거하고, 내려받은 이미지는 다음 실행을 위해 남긴다.

`--evaluate`를 빼면 풀이 결과만 저장한다. 이후 별도로 채점할 수 있다.

```powershell
& $BenchPython benchmarks/swebench/bench.py evaluate --run .theora/swebench/after-review
& $BenchPython benchmarks/swebench/bench.py report --run .theora/swebench/after-review
```

공식 평가기는 `requirements.txt`의 정확한 Git commit으로 고정했다. 평가기는 `python -X utf8`로 `evaluate_entry.py`를 통해 실행해, 평가 데이터 읽기와 컨테이너로 복사되는 `patch.diff`·`eval.sh` 쓰기가 Windows 호스트에서도 UTF-8·LF로 이뤄지게 한다. 평가에는 준비해둔 **로컬 평가 데이터**를 사용하고, 풀이 때 확인한 이미지 digest를 반영한다. 새 평가마다 다른 `run_id`를 만들어 이전 채점 캐시가 새 패치에 재사용되지 않게 한다.

## 결과 읽기

| 파일 | 내용 |
| --- | --- |
| `run.json` | 데이터셋 revision, 바이너리·설정 hash, 문제별 실행 상태·공식 digest·풀이 이미지 ID |
| `predictions.jsonl` | 공식 평가기에 제출할 문제당 최종 패치 하나 |
| `eval-dataset.jsonl` | 같은 문제·이미지로 채점하기 위한 원본 평가 데이터. 풀이에 전달 금지 |
| `summary.json` | 풀이 완료 상태와 공식 해결률을 구분한 요약, 모델별 토큰 |
| `<문제 ID>/result.json` | Theora/Git version, 이미지 HEAD, 준비 commit, 결과 commit, 시간·오류 |
| `<문제 ID>/patch.diff` | 준비 단계의 변경을 제외한 최종 패치 (테스트 파일 포함, 기록용) |
| `<문제 ID>/patch.submitted.diff` | 공식 채점에 제출한 패치. 테스트 경로 블록을 뺀 것. 테스트 경로는 어느 깊이든 `tests/` 아래, 최상위 `test/`·`testing/` 아래, `test_*.py`·`*_test.py`·`conftest.py`이며 rename의 이전 경로도 본다. `django/test/`·`sympy/testing/` 같은 라이브러리 패키지는 소스로 남긴다 |
| `<문제 ID>/engine.log`, `container.log` | 준비·엔진·컨테이너 진단 |
| `<문제 ID>/image-build.log` | 풀이 이미지 빌드·캐시와 원본 digest 기록 |
| `<문제 ID>/runs.json`, `events.jsonl` | 구현·리뷰·Maestro 등 모든 run과 이벤트 |
| `<문제 ID>/judge_usage.json` | 판정기 사용량 |
| `<문제 ID>/effective-settings.json` | 해당 풀이에 적용한 설정 |
| `logs/evaluation/<run_id>/results.json` | 공식 SWE-bench 평가 결과 |

공식 평가기는 숨겨진 채점용 테스트 패치를 우리 패치 위에 적용한다. 우리 패치가 같은 테스트 파일을 고치면 그 적용이 실패해 맞는 수정도 unresolved가 되므로, 제출 패치에서는 테스트 경로 블록을 뺀다. Theora가 작성한 테스트는 `patch.diff`에 남는다.

Theora의 `done`은 SWE-bench 정답 판정이 아니다. 공식 채점 전 `resolved`는 `null`이다. 실패·시간 초과·빈 패치도 선택한 전체 문제 수에 포함한다. `blocked`는 Maestro가 처리할 수 있으므로 곧바로 종료하지 않는다. 끝내 완료하지 못한 실행의 후보 패치는 제출하지 않는다.

입력 토큰은 캐시 입력을 포함한다. `uncached_input_tokens`는 이를 뺀 값이다. 금액은 모델별 제공자 단가와 실제 과금 방식을 적용해 별도 계산해야 한다. 문제별 모든 역할과 실패한 실행도 합산해야 한다.

## 평가 조건과 첫 실행의 확인 사항

- 공식 이미지가 기준 commit 위에 환경 수정 commit을 만들기도 한다. 이미지 HEAD를 `base_commit`으로 강제 reset하지 않는다. 이미지 HEAD와 Theora 등록 후 commit을 각각 기록한다.
- Theora의 자동 생성 gate만 제거한다. 원래 저장소에 있던 gate는 유지한다. 에이전트는 기존 테스트와 스스로 만든 재현 테스트를 실행할 수 있다. 공식 채점 테스트는 gate로 넣지 않는다.
- 첫 실행에서 **Theora worktree의 코드가 실제로 import되는지** 로그로 확인한다. 이미지의 editable install은 원래 `/testbed`를 가리킬 수 있다. 작업 지시에 import 경로 확인과 필요시 worktree 재설치를 포함했다. compiled-extension 저장소까지 자동으로 해결한다고 보장하지 않는다.
- 데이터셋 정답·힌트·채점 스크립트·정답 테스트 목록을 풀이 입력에 넣지 않는다. 공식 평가의 실패 로그를 같은 풀이의 수정 루프에 돌려주지 않는다.
- 풀이 중 원격 저장소는 제거하고 정답 검색을 금지하는 지시를 준다. 제공자 API를 위해 네트워크는 열려 있으며, 엄격한 네트워크 차단 기능은 아니다. 공개 비교 전에는 이벤트에서 정답 조회가 없었는지 확인한다.
- 새 실험은 새 `--out`을 사용한다. 이전 실패를 덮어쓰거나 성공한 문제만 골라 점수를 계산하지 않는다. 20문제 부분집합 결과를 Verified 전체 점수로 표기하지 않는다.
- 공식 Verified 리더보드의 제출 자격은 별도다. 로컬 실행 도구는 공식 등록 승인을 의미하지 않는다.

## 개발 검증

추가 패키지나 실계정 없이 실행한다.

```text
python -B -m unittest discover -s benchmarks/swebench -p "test_*.py" -v
python -B benchmarks/swebench/bench.py --help
```

테스트는 문제 선택·입력 분리·원본 보존·패치 추출(커밋된 변경과 새 파일 포함)·중단 상태·실패 분모·설정 보존을 확인한다. Docker/Theora/모델 연결의 실제 검증을 대신하지 않는다.

## 공식 근거

- [SWE-bench 평가 안내](https://www.swebench.com/SWE-bench/guides/evaluation/)
- [CLI와 로컬 평가 데이터](https://www.swebench.com/SWE-bench/reference/cli/)
- [고정한 평가기 코드](https://github.com/SWE-bench/SWE-bench/tree/02e7a74ffd0b707aab73d203fe87bdc7c76afc8e)
- [첫 Sympy 문제의 환경](https://github.com/SWE-bench/swe-bench-tasks/tree/main/tasks/sympy__sympy-20590)
- [제출 조건](https://github.com/SWE-bench/experiments/blob/main/checklist.md)
- [Git 소스 체크섬](https://www.kernel.org/pub/software/scm/git/sha256sums.asc)
