# 결함은 같은 원인의 자리까지 한 번에 다룬다 (cause-scope)

"같은 원인이 남은 다른 자리도 함께 고친다"는 규칙은 지금 리뷰 지적을 고치는 fix round에만 걸려 있다. Task가 처음부터 결함을 고치는 일일 때의 첫 구현·첫 리뷰와, 리뷰어가 새 결함을 지적하는 순간에는 이 규칙이 닿지 않는다. 그래서 같은 원인의 형제 자리가 첫 리뷰를 통과하거나, round마다 같은 원인의 다른 경로가 새 지적으로 하나씩 나온다. 이 Goal은 규칙을 결함을 다루는 모든 자리(고칠 때와 지적할 때)로 넓힌다. 엔진 코드는 바꾸지 않고 하네스·역할 계약·문서만 바꾼다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션): SWE-bench Verified 20문제(pilot20, seed 17)에서 같은 모델(gpt-6-luna max)로 하네스만 바꿔 비교한 결과를 보고 리뷰 개선부터 하기로 했다. 방향은 운영 세션이 제안하고 사용자가 정했다: 첫 리뷰에도 같은 원인의 형제 경로 확인을 적용하고, 지적에는 같은 원인을 공유하는 경로를 함께 적게 해 수정 round를 줄인다.

측정(`.theora/swebench/`의 `pilot20-luna-sol`·`pilot20-codex-luna`, 각 `summary.json`과 문제별 `runs.json`·`patch.diff`):

| | Theora luna-sol (구현 luna, 리뷰 sol) | Codex CLI 단독 (luna) |
| --- | --- | --- |
| 공식 resolved | 16/20 | 17/20 |
| 20문제 풀이 시간 합 | 142분 | 44분 |
| 캐시 안 된 입력 토큰 | 2.79M | 1.06M |

Theora가 진 두 문제의 원인:

- **django-11728**: 이슈의 결함(패턴 끝 그룹을 놓침)이 `replace_named_groups`와 `replace_unnamed_groups` 두 함수에 같은 반복문 구조로 있었다. implementer는 앞의 함수만 고쳤고, sol 첫 리뷰는 24초 만에 pass했다. Codex CLI는 두 함수를 함께 고쳐 통과했다. 첫 구현·첫 리뷰 어디에도 "같은 원인의 다른 자리" 확인이 요구되지 않는다.
- **django-15554**: 같은 원인(JOIN 재사용 판정이 FilteredRelation identity를 구별하지 못함)의 다른 경로가 매번 하나씩 나왔다. 독립 리뷰의 새 지적은 r1 정방향 FK의 두 필터, r2 일반 JOIN 선행, r3 일반 JOIN 후행이었고, cause 판정의 `증상만 막음` 사유는 r2에서 ON 조건 안 Case/When, r4에서 WHERE의 reuse 집합이라는 경로 하나씩을 들었다. implementer는 매번 지적된 경로만 고쳤고, 4번째 round 중 30분 한도에 걸렸다. 리뷰어 지적이 맞았는지는 공식 이미지에서 리뷰어가 적은 쿼리를 원본·Codex 패치·정답 패치에 실행해 확인했다(`.theora/evidence/cause-scope/probe-15554.txt`, 입력은 같은 폴더의 `test_review_probe.py`·`run.sh`): r1·r2·r3의 리뷰 지적과 r4의 WHERE 경로는 정답 패치가 처리하는 실제 결함이었고, SWE-bench가 resolved로 채점한 Codex 패치는 r1·r3에서 `ON clause references tables to its right` SQL 오류를 낸다. Case/When 경로는 정답 패치에서도 오류다. 즉 지적은 대부분 맞았고, 비용은 같은 원인의 경로가 한 round에 하나씩 나온 데서 생겼다.

결과(착륙 뒤 참이어야 하는 것):

1. 하네스(`AGENTS.md`)의 원인 규칙이 결함을 다루는 모든 경우에 걸린다: Task가 고치는 결함, gate 실패, 리뷰 지적. 고치는 쪽은 깨진 가정·규칙과 그 자리를 찾아 고치고 같은 원인을 공유하는 다른 자리(같은 논리의 형제 함수, 같은 소유 지점으로 들어오는 다른 경로)도 함께 고친다. 지적하는 쪽은 그 원인과 같은 원인을 공유하는 경로를 함께 적는다.
2. implementer 계약: Task가 결함 수정이면 첫 round부터 위 규칙대로 원인과 형제 자리를 찾고, submit summary에 원인과 확인한 다른 자리를 적는다. fix round의 `cause` 규칙은 지금 그대로다.
3. reviewer 계약: (a) diff가 고치려는 결함에 대해 같은 원인을 공유하는 형제 경로를 확인하고, 같은 결함이 남은 경로는 blocking(불완전한 수정)이다. (b) 지적하는 결함마다 원인과 소유 지점을 적고, 그 원인을 공유하는 경로를 찾아 찾은 경로 전부를 지적에 적는다. 새 지적은 원인 하나에 finding 하나로 묶는다. 미해결 이전 지적은 지금처럼 번호마다 `reraises` 하나로 다시 올리며, 그 원인의 경로는 다시 올린 finding에 적고 같은 원인으로 따로 새 finding을 만들지 않는다. 두 이전 지적이 같은 원인이면 각각 다시 올리고 공통 원인을 적는다. 이미 본 증상을 묶으라는 지금 문장은 이 규칙이 대신한다. 이전 지적의 해결 판정 기준("Prior findings and dispositions" 절, cause 계약과 글자 단위로 같음)은 바꾸지 않는다.
4. cause 계약: 미해결(`증상만 막음`) 사유에 원인이 남은 자리를 하나가 아니라 찾은 자리 전부 적는다. 판정 기준 문단은 바꾸지 않는다.
5. DESIGN §12.2·§12.3·§12.3-1과 REVIEW-PROTOCOL §4가 같은 규칙을 현재 동작으로 적는다.

확인:

- 리뷰 전 필수(implementer): `go test ./core/agent -run '^TestRoleFiles$' -count=1`. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영 세션, 미실행, 실행 시점은 사용자가 정한다): 벤치 도구는 지금 `bench/source-only-patch` 브랜치에 있다(테스트 경로 블록을 뺀 제출, Codex CLI 기준선). 그 브랜치 checkout의 루트에서 Docker CLI는 PATH 앞에 `C:/Program Files/Docker/Docker/resources/bin`을 두고, 아래 `bench.py …`는 모두 `& .\.theora\swebench-venv\Scripts\python.exe benchmarks/swebench/bench.py …`로 실행한다.
  1. `bench.py build --source <이 Goal이 착륙한 main checkout> --out .theora/swebench/bin/theora-cause-scope`
  2. `bench.py prepare --out .theora/swebench/cause2 --revision 78f471bf655a3137b2e8a75af1501690ec009ec3 --instances django__django-11728 django__django-15554` 뒤 `bench.py images --prepared .theora/swebench/cause2`
  3. n=1,2,3마다 `bench.py run --prepared .theora/swebench/cause2 --out .theora/swebench/cause2-luna-sol-<n> --label cause-scope-<n> --theora .theora/swebench/bin/theora-cause-scope --settings .theora/swebench/settings/luna-sol.json --auth-dir .theora/swebench/home/.theora/config --timeout 1800 --evaluate`
  4. 문제별 resolved, 독립 리뷰·cause 판정 round 수, 풀이 시간을 `pilot20-luna-sol`·`pilot20-codex-luna`의 같은 문제와 나란히 `.theora/evidence/cause-scope/`에 적는다.
  기대: 11728에서 첫 리뷰가 형제 함수를 지적하거나 첫 구현이 두 함수를 함께 고친다. 15554에서 첫 blocking 지적이 같은 원인의 경로를 둘 이상 담는다. 두 문제·세 번이라 resolved 수는 약속하지 않는다.
- 착륙 뒤 운영 관찰(운영 세션, 미실행): 첫 리뷰의 blocking이 늘어 round가 오히려 많아지는지 본다. 이 Goal 착륙일 D 이후 review를 거친 일반 Task(비교 Goal·`goal-review` 제외, `metrics.py`의 집계 대상)가 50개 이상 쌓인 뒤 이미 지난 UTC 날짜 E로 `.theora/evidence/precheck`에서 `python metrics.py <D> <E>`를 실행해 round≥2 Task 비율을 기준선(49.6%, `baseline-20261026.txt`)과 함께 적는다. 같은 기간 다른 Goal의 효과와 섞이므로 기록만 하고 목표 수치는 두지 않는다.

## 1. 부족한 것

- 1-1 하네스 `AGENTS.md`의 원인 규칙은 "리뷰 지적·gate 실패는"으로 시작한다. implementer 계약에서 원인·형제 자리 문장은 fix round 단락(dispositions의 `cause`)에만 있고, "Implement and check the result" 절에는 없다. DESIGN §12.2도 fix round 문장으로만 적는다. 그래서 Task 자체가 결함 수정일 때의 첫 구현에는 이 규칙이 걸리지 않는다(11728).
- 1-2 reviewer 계약에서 "같은 원인이 caller·sibling path에 남았는가"는 "Prior findings and dispositions" 절의 fixed 판정 기준에만 있다. 첫 리뷰에서 diff가 스스로 고친 결함의 형제 경로를 보라는 문장이 없다(11728). cause 역할도 fixed 번호만 판정한다.
- 1-3 reviewer가 새 결함을 지적할 때는 "What deserves a finding" 절의 "If several symptoms share one cause and one fix, explain them in one focused finding"뿐이다. 이미 본 증상을 묶으라는 말이고, 원인을 공유하는 다른 경로를 찾으라는 말은 없다. 그래서 같은 원인의 경로가 round마다 하나씩 새 지적이 된다(15554).
- 1-4 cause 계약의 미해결 사유는 "remaining broken rule and location"으로 자리 하나를 적게 되어 있어, 15554의 r2·r4처럼 원인이 남은 경로가 판정마다 하나씩 나온다.
- 1-5 길이: reviewer `agent.md`+`theora.md`는 현재 19,908자로 상한 20,000자(§12.1, `TestRoleFiles`)에 붙어 있다. 규칙을 더하려면 같은 양을 줄여야 한다. `roles/reviewer/theora.md`의 "Check coexistence…" 단락 앞 두 문장(운영과의 동거 항목, 설계 리뷰 네 질문)은 같은 파일이 따르라고 지시하는 REVIEW-PROTOCOL §4의 "운영과의 동거" 항목·"설계 리뷰" 네 질문과, 같은 파일 셋째 단락("Apply REVIEW-PROTOCOL §4's design-review checklist and four questions")을 되풀이한다.

## 2. 변경

### 2.1 하네스

`AGENTS.md`의 원인 규칙 문장을 결함 일반으로 넓힌다. 뜻: 결함(Task가 고치는 결함, 리뷰 지적, gate 실패)은 고치기 전에 그것을 가능하게 한 원인(깨진 가정·규칙·구조와 그 위치)을 찾아 그 자리에서 고치고, 같은 원인을 공유하는 다른 자리(같은 논리의 형제 함수, 같은 소유 지점으로 들어오는 다른 경로)도 함께 고친다. 결함을 지적하는 쪽도 원인과 그 원인을 공유하는 경로를 함께 적는다. 같은 round의 지적은 공통 원인으로 먼저 묶는다는 문장, 국소 수정은 해결이 아니라는 문장, 응답에 지적마다 원인과 고친 위치를 적는다는 문장은 그대로 둔다.

### 2.2 implementer 계약

"Implement and check the result" 절에 한 문장을 둔다: Task가 결함을 고치는 일이면 지적이 없어도 깨진 가정·규칙과 그 자리를 찾고, 같은 원인을 공유하는 형제 함수·다른 경로를 검색해 함께 고치며, submit summary에 원인과 확인한 다른 자리를 적는다. fix round 단락의 `cause` 문장은 바꾸지 않는다.

### 2.3 reviewer 계약

"What deserves a finding" 절에 원인 범위 단락을 둔다. 뜻: diff가 고치려는 결함과 리뷰어가 지적하는 결함마다 깨진 가정·규칙과 그 소유 지점을 적고, 그것을 공유하는 호출 경로와 형제 경로를 찾는다. diff의 수정 뒤에도 같은 결함이 남은 형제 경로는 그 수정에 대한 blocking 지적이다. 찾은 경로는 전부 지적에 적어 한 round로 닫을 수 있게 하고 다음 round로 미루지 않는다. 묶는 단위와 번호 연결은 구분한다: 새 지적은 원인 하나에 finding 하나다. 미해결 이전 지적은 "Prior findings and dispositions" 절대로 번호마다 정확히 하나의 finding을 `reraises`로 다시 올리고(§7.3, submit 검증이 번호마다 하나를 요구한다), 그 원인에서 찾은 경로는 다시 올린 finding에 적으며 같은 원인으로 따로 새 finding을 만들지 않는다. 같은 원인인 이전 지적이 둘이면 각각 다시 올리고 각 finding에 공통 원인을 적는다. 같은 절의 "If several symptoms share one cause…" 문장은 이 단락이 대신하므로 지운다. 이 단락은 지적의 범위를 정할 뿐 blocking의 기준(구체적 미충족·재현 가능한 결함·규칙 위반)과 "Avoid speculative chains" 문장을 바꾸지 않는다. "Prior findings and dispositions" 절은 cause 계약과 글자 단위로 같아야 하므로(§12.3-1) 손대지 않는다.

길이는 1-5의 `roles/reviewer/theora.md` 두 문장을 지워 맞춘다. 그 단락의 사람 설계 리뷰 두 문장("Human design review uses…", "In that human path…")은 남긴다. 결과 reviewer `agent.md`+`theora.md`가 20,000자 이하여야 한다.

### 2.4 cause 계약

미해결 항목의 사유를 적는 문장(submit 절)에서 "remaining broken rule and location"을 원인이 남은 자리를 찾은 만큼 전부 적는 뜻으로 바꾼다. 판정 기준 문단("A fixed finding is resolved only when…")은 reviewer와 글자 단위로 같아야 하므로 바꾸지 않는다.

### 2.5 문서와 계약 테스트

- DESIGN §12.2: fix round 문장 앞에 Task 자체가 결함 수정일 때의 원인·형제 자리 규칙을 적는다.
- DESIGN §12.3: blocking 정의 문단 뒤에 원인 범위(형제 경로 확인, 원인 하나에 finding 하나, 찾은 경로 전부)를 적는다.
- DESIGN §12.3-1: 미해결 사유가 원인이 남은 자리를 전부 적는다고 적는다.
- REVIEW-PROTOCOL §4 머리 문단에 같은 원인 범위 규칙을 사람 쪽 리뷰에도 적용한다고 적는다.
- `TestRoleFiles`의 reviewer·implementer·cause 문구 표에 새 규칙의 핵심 문구 줄을 더하고, reviewer의 지운 문장이 표에 있으면 뺀다. TESTS.md RoleFiles 계약 문장이 이 규칙을 덮지 않으면 같은 문장에 더한다.

## 3. 하지 않는 것

- 엔진 코드·tool 스키마는 바꾸지 않는다. finding에 경로 목록 칸을 더하거나 경로 수를 기계로 세는 검사는 두지 않는다. 같은 원인인지는 판단이 필요해 기계 규칙으로 가를 수 없다.
- reviewer에게 명령·테스트 실행 권한을 주지 않는다(§12.3 읽기 전용). 15554에서 리뷰어의 소스 추적 지적은 실행 확인 결과 대부분 맞았다.
- "Prior findings and dispositions"와 cause 계약의 해결 판정 기준 문단, `reraises`의 번호 규칙(§7.3)은 바꾸지 않는다.
- 벤치 설정(gate 없음, 30분 한도)은 바꾸지 않는다. 같은 조건에서 전후를 비교한다.
- 정답 패치도 처리하지 않는 경로를 요구하는 지적(15554의 Case/When)을 따로 막는 규칙은 넣지 않는다. 이번 측정에서 1건이고 그것이 과한 요구인지는 정답 패치만으로 정할 수 없다.

## 4. Task

Task 하나다. 계약·문서만 바뀌므로 엔진 동작 상태는 바뀌지 않는다. store의 열린 Task 중 `judge-choice`(§12.9)가 `docs/core/design/12-roles.md`를, 여러 Goal의 Task가 `docs/core/TESTS.md`를, store에 blocked로 남은 `required-check-scope`·`theora-link`가 `core/agent/contract_role_files_test.go`를 허용 경로에 둔다. 고치는 절·계약 줄이 다르며 같은 파일을 함께 고치면 §4.8의 충돌 round가 푼다.

1. **`cause-scope` — 결함은 같은 원인의 자리까지 한 번에 다룬다** (계약·문서 문장 + 계약 테스트 줄, production 코드 없음). deps 없음. 읽기: 이 설계 §0~3, DESIGN §7.3(prior·reraises)·§12.1(계약 길이)·§12.2·§12.3·§12.3-1, REVIEW-PROTOCOL §4, `roles/reviewer/agent.md`의 "What deserves a finding"·"Prior findings and dispositions", `roles/implementer/agent.md`의 "Implement and check the result"·fix round 단락, `roles/reviewer/theora.md`, `roles/cause/agent.md`, `AGENTS.md`. 부족한 것: 1-1~1-5. 완료 조건: §0 결과 1~5가 `AGENTS.md`·세 역할 계약·DESIGN·REVIEW-PROTOCOL에 반영되고, reviewer `agent.md`+`theora.md`가 20,000자 이하이며, `TestRoleFiles`가 새 규칙 문구를 검사하고 gate가 통과한다. 리뷰 전 필수 검사는 `go test ./core/agent -run '^TestRoleFiles$' -count=1`이다. 전체 검사는 gate가 한다. 변경 허용 경로: `AGENTS.md`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `roles/reviewer/theora.md`, `roles/cause/agent.md`, `core/agent/contract_role_files_test.go`, `docs/core/design/12-roles.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/TESTS.md`.

설계자 확인: 위 리뷰 전 필수 검사를 적힌 그대로 2026-10-26 main `fa649622`에서 실행해 exit 0이었다(`ok github.com/almightie0214/igor-theora/core/agent 0.633s`).
