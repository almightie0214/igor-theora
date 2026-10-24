# 수정 round의 원인 수정을 리뷰 전에 한 번 더 판정한다 (cause-check)

리뷰 지적을 고친 implementer가 submit하면 엔진은 그 submit을 받기 전에 원인 판정을 한 번 돌린다. 판정은 리뷰어 모델이 읽기 도구로 하고, 직전 지적과 `fixed` 처리만 본다. 원인을 닫지 않고 증상만 막은 `fixed`가 있으면 submit을 종료 없이 돌려보내고, implementer는 같은 대화·같은 round에서 다시 고친다. 모두 닫았으면 지금처럼 capture·gate·독립 리뷰로 간다. 원인 수정 판정을 독립 리뷰 한 번에 맡기지 않고, 수정 직후에 따로 한 번 더 묻는 것이 목적이다.

## 0. 결과

사용자 요청(2026-10-24), 순서대로:

- "'리뷰의 지적사항을 국소수정하지 않고 원인을 파악해서 근본적으로 해결했는가?' 에 대한 게이트를 jev로 놓을 수 있을까?"
- "같은 판정을 여러번 해야겠어. 왜냐면 지금 계약에도 '지적사항만 좁게 고치지 않고 원인을 해결한다.' 같은 내용이 써있을텐데, 리뷰떄마다 다시 물어보면 안지켜지는게 많거든."
- Jev 측정이 기준에 못 미친 뒤: "판정을 읽기 도구 가진 에이전트(리뷰어 모델, 직전 지적·cause만 확인)로 바꾸고 같은 51건을 후보 commit에서 재생해 측정해. 결과 보고 초안 써."

지금 계약에 이미 있는 것: implementer 계약은 `fixed`에 `cause`를 요구하고 "Fix at the cause, not at the reported line"이라고 적는다. 다음 리뷰어는 원인이 닫혔을 때만 `prior.resolved`를 true로 둔다(fix-at-cause). 그런데 이 원인 판정은 round마다 리뷰어 한 번이 diff 전체를 리뷰하면서 함께 할 뿐이다.

측정(2026-10-24, 근거 `.theora/evidence/cause-check/`의 `rows.json`·`jev*.json`·`agent/`, 운영 DB 읽기 전용):

- **표본.** G-270 착륙(2026-10-20) 뒤 Task 리뷰의 `fixed` 처리 207건이다.
  - 양성: 다음 리뷰가 `증상만 막음`으로 판정한 11건 전부.
  - 음성: resolved 196건 중 무작위 40건.
  - 표본 51건은 리뷰 round 42개에서 나왔다. 양성을 전부 넣었으므로 판정이 걸린 비율은 운영 비율이 아니다.
  - goal-review·설계 리뷰의 `증상만 막음` 3건은 코드 Task round가 아니어서 뺐다.
- **Jev**(`jev-1.14.0`). 지적·`cause`·round diff를 주고 noul 질문 두 개를 물었다.
  - 직전 후보부터의 전체 diff: AUROC 0.599 / 0.598.
  - 그 round에 고친 파일만: AUROC 0.605 / 0.595.
  - diff 길이만으로 가른 기준선(0.756)보다도 낮다. 원인이 남은 자리는 대개 diff 밖(다른 호출 지점·형제 경로)에 있어서 diff만으로는 판정할 수 없다.
- **읽기 도구 에이전트.** gpt-6-astra high를 Codex CLI read-only sandbox에서 돌렸다. 각 후보 commit의 worktree에서 지적 하나와 그 처리, 두 commit만 보고 판정했다.
  - AUROC 0.923(`p_symptom`).
  - `closed:false`로 양성 11/11을 잡았다. 판정이 걸린 것은 51건 중 24건이다.
  - 판정 하나에 약 5.1만 토큰이 들었고, 4개 병렬로 51건에 16분 걸렸다.
- **리뷰어와 엇갈린 13건**(리뷰어 resolved, 에이전트 미해결).
  - 1건(console-all-projects/console-target)은 같은 Goal의 goal-review가 나중에 같은 원인으로 다시 지적했다. 리뷰어가 놓친 것을 이 판정이 잡은 사례다.
  - 2건은 허용 경로 밖 변경의 `adjacent` 근거를 다투는 범위 지적이다. 재생에는 submit `adjacent`를 주지 않아 "근거를 확인할 수 없음"으로 나왔다.
  - 나머지 10건은 참·거짓을 아직 가르지 못했다. model-window-roles/shown-window도 여기에 넣는다. 뒤의 goal-review 지적은 같은 분기였지만 원인이 달랐다.
- **이 수치는 측정 환경의 결과다.** 엔진 판정과 다른 점은 다음과 같다.
  - 재생은 지적 하나씩 판정했고 엔진은 round의 `fixed` 묶음을 한 번에 판정한다.
  - 재생 에이전트는 Codex sandbox에서 명령을 실행할 수 있었고 일부 판정은 실행 결과를 근거로 들었다. 엔진 reviewer 도구에는 `run`이 없다.
  - "두 commit 밖은 보지 말라"는 지시만 했고 강제하지 않았다.
  - 출력은 JSON 한 줄이었다.
  - 그래서 착륙 뒤 운영 관찰로 엔진 판정 자체를 다시 본다.

결과:

- **판정 자리는 지금의 submit 확인이다.** 엔진은 이미 implementer submit을 받기 전에 허용 경로 확인(`checkSubmitScope`)을 하고, 걸리면 종료 없는 안내로 돌려보낸다. 원인 판정은 그 확인을 통과한 뒤 같은 자리에서 한다. 판정이 열리는 조건은 셋이다.
  - round 메시지에 지적이 있다(리뷰 `changes_requested`나 goal-review 지적으로 시작한 round).
  - submit의 dispositions에 `fixed`가 하나라도 있다.
  - 이 round에서 아직 원인 판정 안내가 implementer에게 전달되지 않았다. 전달 여부는 허용 경로 안내와 같은 방식으로 정한다. 이 attempt의 implement run events에 첫 줄이 `cause check notice: round <n>`인 submit `tool_result`가 있으면 전달된 것이다.
  - lane submit에서는 열지 않는다. round는 쓰지 않으므로 마지막 보통 round에서도 판정한다.
- **판정 run은 implement의 자식 run이다.** lane과 같은 예약 Task(`theora-lanes/lanes`)에 `parent_run`을 implement run으로 둔 `review` stage run을 연다.
  - Task의 run 목록·재시작 순서·교훈 기록에 끼지 않는다.
  - 사용량은 lane처럼 부모 Task로 귀속된다.
  - 시작 초기화는 열린 lane처럼 interrupted로 닫고, 사용자 정지는 열린 자식 run이 끝나기를 기다린다.
- **판정 대상은 submit 시점의 worktree다.** 엔진은 허용 경로 확인이 만든 submit tree(`SubmitTree`)를 쓴다. 판정 run의 diff 범위는 직전 후보에서 이 tree까지다. goal-review Task의 round 1처럼 직전 후보가 없으면 attempt base부터 본다. implementer는 submit 도구 호출 안에서 기다리고 lane은 이미 합류했으므로, 판정 중에는 worktree에 쓰는 쪽이 없다.
- **판정 run은 자기 역할 `cause`로 돈다.** 일반 reviewer 계약을 조립하지 않는다.
  - 역할 계약은 `roles/cause/agent.md`와 `roles/cause/tools.md`다. `theora.md`는 두지 않는다.
  - 그래서 reviewer 계약(`agent.md`·`theora.md`·`tools.md`)의 일반 리뷰 의무는 판정 run에 들어가지 않는다. 일반 리뷰 의무는 모든 prior 판정, gate 대조, 변경 전체 검사, 새 blocking 지적, 코드 예산, `submit_review`다. reviewer 계약은 바꾸지 않는다.
  - 하네스 규칙(AGENTS.md)과 공용 도구 안내(`roles/tools.md`)는 다른 저장소 역할처럼 붙는다.
  - 모델 사슬·한도·도구 권한(읽기 전용: `read_file`·`list_dir`·`search`·`read_output`·`diff`)은 reviewer와 같다. 역할별 모델 설정은 따로 두지 않고 reviewer 설정을 쓴다.
- **판정 run의 입력은 그 역할의 packet뿐이다.** `BuildPacket`의 `cause` 갈래는 아래 목록만 쓴다.
  - Goal 맥락, Task spec·허용 경로.
  - `# Cause check` 머리와 범위(직전 후보..submit tree)·diff stat.
  - 허용 경로 밖 변경 파일과 submit `adjacent`의 대조 자료.
  - round의 지적 전부와 이번 submit의 dispositions(`cause` 포함), 판정할 `fixed` 번호.
  - 질문과 `submit_cause` 안내.
  - 이 목록은 쓸 것을 고르는 방식이라, 일반 리뷰 packet의 나머지(gate, 예산, 동기화 리뷰, implementer 주장, 이전 attempt, 판정 지시)는 처음부터 들어가지 않는다. 자료 출력을 일반 리뷰와 함께 쓰는 helper(`writeAllowedChanges`·`writeReviewContext`)는 자료와 리뷰 지시를 나누어, `cause` 갈래는 자료만 쓴다.
  - 질문은 측정에 쓴 질문과 같다: 이 변경이 지적이 비롯된 원인을 닫아서 지적의 규칙이 적용되는 어디에서도 더 실패하지 않는가. 지적된 입력이나 줄만 막고 깨진 가정·규칙이 남았으면(지적된 자리든, 다른 호출 지점·형제 경로든) 닫히지 않은 것이다.
- **판정 결과는 `submit_cause`다.**
  - `prior`는 `fixed`인 지적 번호를 정확히 한 번씩 덮는다. 항목은 `finding`, `resolved`, `reason`이고, 닫히지 않은 것의 reason은 `증상만 막음`으로 시작한다.
  - verdict와 새 지적은 없다. 결과는 엔진이 `resolved`에서 정한다. 그래서 미해결이 있는데 통과로 끝나는 제출은 만들 수 없다.
- **판정 뒤.**
  - 모두 resolved면 submit을 받는다. 그 뒤는 지금과 같다.
  - 하나라도 미해결이면 submit을 받지 않고 안내를 돌려준다. 첫 줄은 `cause check notice: round <n>`이고, 미해결 지적 번호마다 판정 reason이 붙는다. 마지막에 "원인을 고친 뒤 같은 번호로 dispositions를 다시 써서 submit한다. 판정에 동의하지 않으면 근거와 함께 rejected로 바꿔도 된다"라고 적는다.
  - 같은 round의 다음 submit은 판정 없이 받는다(조건 셋째).
  - 판정은 round당 한 번만 실행한다. 안내가 전달되지 않았는데 이 round의 판정 run이 이미 succeeded로 끝나 있으면 새로 판정하지 않는다. 그 run의 저장된 결과가 모두 resolved면 submit을 받고, 미해결이 있으면 그 결과로 같은 안내를 만들어 돌려준다. 판정 run의 저장과 부모 implement의 안내 저장은 따로 일어나므로, 그 사이에 프로세스가 끝나도 거절이 사라지지 않게 하려는 것이다.
  - 다음 독립 리뷰는 지금처럼 round의 원래 지적 전부와 마지막으로 받아들여진 dispositions를 받아 다시 판정한다. 그래서 원인 판정은 지적 한 묶음마다 판정 run 한 번, 독립 리뷰 한 번으로 두 번 묻는다.
- **판정은 부모 implement의 실행 경계 안에서 돈다.** submit 확인 hook은 submit 호출을 처리하는 loop의 context를 받는다. 판정 run의 context는 거기서 만들어지므로, 부모 run의 시간 한도 만료·취소·사용자 정지가 판정을 멈춘다. 이때 판정 run은 interrupted로 닫고 submit은 받지 않는다. 부모 loop는 지금처럼 자기 한도·취소 경로로 끝난다. 판정 run 자신의 reviewer 한도는 지금 reviewer 설정을 쓰고, 그 한도로 끝난 것은 아래 판정 실패다.
- **판정이 실패해도 submit을 막지 않는다.**
  - 판정 run이 부모 context 종료 없이 판정 없이 끝나면 그 실패로 run 행을 닫고, WARN을 남긴 뒤 submit을 받는다. provider 거절·불가, `no_submit`, 판정 run 자신의 예산, internal_error 등이 여기에 든다.
  - provider 관측의 효과(인증 정지, provider backoff)는 지금 규칙 그대로 남긴다. 계정의 실제 상태라서, 이어지는 독립 리뷰도 같은 상태를 만나기 때문이다.
- **재시작.** 판정 중 프로세스가 끝나면 열린 판정 run은 시작 초기화가 interrupted로 닫고, implement는 지금의 재진입으로 이어진다. 결과 없는 submit 호출은 대화에서 빠진다. 다시 submit하면 succeeded 판정이 없으므로 한 번 더 판정한다. 판정이 succeeded로 저장된 뒤 안내 저장 전에 끝났으면, 다음 submit이 저장된 결과로 안내를 돌려준다(위 "판정 뒤"). lane 재진입 안내(`laneRestart`)는 implement stage 자식 run만 lane으로 적는다.
- **문서.** 다음이 위를 현행 동작으로 적는다: DESIGN §1.2(LLM 방향 감독은 여전히 두지 않는다. 원인 판정은 중간 diff의 방향 감독이 아니라, submit 시점에 직전 지적의 `fixed`만 다시 판정하는 것이다), §4.3-2(implement의 submit 확인과 자식 run), §5(`runs.parent_run`이 lane과 원인 판정 run을 가리키고 판정 토큰도 부모의 Implement 사용량에 귀속), §7.3(submit 확인 순서, `submit_cause`), §7.6(판정 run이 부모 실행 경계 안에서 돔), §7.7(cause 모드 packet), §7.8(원인 판정 안내), §12(새 역할 `cause`: reviewer 설정으로 도는 원인 판정 run과 그 계약 파일), `cause` 역할 계약·도구 문서.

확인:

- 리뷰 전 필수(implementer): `go test ./core/agent -count=1`과 `go test ./core/engine -run 'TestTaskAttempt|TestRestart' -count=1`. 사례는 다음과 같다.
  - 지적 round의 `fixed` submit에서만 판정 run이 열린다.
  - 미해결 판정은 종료 없는 안내가 되고, 같은 round의 다음 submit은 판정 없이 받는다.
  - 모두 resolved면 바로 받는다.
  - `rejected`뿐인 submit과 gate 실패 round는 열지 않는다.
  - provider 실패는 submit을 받는다.
  - 판정 중 재시작하면 열린 run이 닫히고, 다시 submit하면 판정한다.
  - 판정 succeeded 저장 뒤 안내 저장 전에 재시작하면, 다음 submit이 새 판정 없이 저장된 결과로 같은 안내를 받는다.
  - 재시작 안내에 판정 run이 lane으로 섞이지 않는다.
  - 부모 시간 한도가 판정 중에 끝나면 판정 run이 interrupted로 닫히고 submit은 받지 않는다.
  - `submit_cause`가 `fixed` 번호를 빠뜨리거나 겹치면 tool 오류다.
  - 다음 독립 리뷰의 packet에 원래 지적 전부가 남는다.
  - `cause` 역할 spec의 Instructions에 reviewer 계약이 없고, `cause` 계약과 하네스·공용 도구 안내만 있다. packet에는 목록 밖 절이 없다. 일반 리뷰 packet은 그대로다.
  - 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영 세션): 판정 run 30건이 쌓이면 다음을 적는다.
  - 판정이 열린 round 수와 그중 걸린 round 수, 판정한 `fixed` 지적 수와 그중 미해결 수. 분모는 둘 다 운영값이며 측정의 24/51과 견주지 않는다.
  - 걸린 지적이 다음 submit에서 고쳐졌는지 rejected로 바뀌었는지, 다음 독립 리뷰가 그것을 resolved로 봤는지.
  - 다음 독립 리뷰의 `증상만 막음` 수.
  - attempt당 round 중앙값과 `review_rejected` 실패 수.
  - 판정 run의 토큰·시간과 implement가 기다린 시간.
  - 판정 실패(fail-open) 수.
  - 측정의 미확인 10건 중 운영 세션이 코드를 직접 보고 참·거짓을 가른 결과도 함께 적는다. 목표 수치는 두지 않는다. 걸린 지적의 절반 이상이 rejected로 바뀌고 그 거절이 독립 리뷰에서 받아들여지면, 질문 문구와 판정 도구를 다시 본다.

## 1. 부족한 것

- 1-1 implementer submit 확인 hook(`Spec.CheckAdjacent`, 엔진 쪽 `checkSubmitScope`)은 허용 경로 하나만 본다. 이름도 그 하나를 가리킨다. hook과 `finishSubmit`은 context를 받지 않아서, 엔진이 잡아 둔 바깥 context만 쓴다. 부모 loop의 `MaxRunDuration` context는 닿지 않는다.
- 1-2 엔진에 implement 중 reviewer 역할 자식 run을 열고 기다리는 경로가 없다. lane(`delegate`)은 implementer 역할의 비동기 자식 run뿐이다.
- 1-3 `laneRestart`가 부모의 자식 run을 모두 lane으로 적는다.
- 1-4 agent에 판정 run의 역할이 없다. 역할 이름으로 고르는 곳이 모두 그렇다: `prepareSpec`의 역할 목록, 저장소 역할 목록(`repositoryRoles`), 도구 안내·종료 안내, `toolSpecs`·`toolAvailable`, `terminal`, `BuildPacket`, 엔진의 `ContractSources`·`agentModel`. `submit_cause`와 그 검증도 없다.
- 1-5 `writeAllowedChanges`·`writeReviewContext`가 자료 출력과 일반 리뷰 지시(§3 위반은 blocking, 모든 prior·reraise·새 blocking)를 한 함수에 섞어 둔다.
- 1-6 DESIGN §1.2·§4.3-2·§5·§7.3·§7.6·§7.7·§7.8·§12가 위 동작을 적지 않는다. §1.2는 별도 모델의 중간 diff 리뷰를 두지 않는다고 하고, §5는 `runs.parent_run`을 lane만 쓴다고 적는다.

## 2. 설계

- **hook.** `Spec.CheckAdjacent`를 `Spec.SubmitNotice func(context.Context, Submit) (string, error)`로 바꾼다. `terminal`·`finishSubmit`은 submit 호출을 처리하는 loop context를 받아 hook에 넘긴다. 엔진 쪽은 `submitNotice(ctx, a, submit)`가 `checkSubmitScope` 안내가 비었을 때만 `checkCause`를 부르고, 먼저 나온 안내를 돌려준다. agent 쪽 `finishSubmit`의 안내 처리(`pauseCalls`, 종료 없음)는 그대로 쓴다. hook이 돌려준 context 오류는 submit 거절로 바꾸지 않고 loop 오류로 돌려준다.
- **`checkCause`**(core/engine 새 파일).
  - 열림 조건(§0)을 본다. 안내가 전달됐는지는 `storedSubmitNotice`와 같은 events 조회로 정한다(머리 `cause check notice: round <n>`). 전달되지 않았으면 이 attempt·round의 implement run들을 부모로 둔 `review` stage 자식 run 중 succeeded가 있는지 본다(`LaneRuns`). 있으면 그 결과로 판정 뒤 처리만 한다.
  - `SubmitTree`의 tree를 얻고, 자식 run 행을 `theora-lanes/lanes`·`review`·`parent_run`·attempt·round·worktree·base(직전 후보)·candidate(tree)로 연다.
  - 아래 판정 spec(역할 `cause`)으로 `agent.Run`을 동기 실행한다. 이때 Base는 직전 후보, Candidate는 tree, DiffBases는 없다.
  - 결과를 행에 기록하고 닫는다. 실패는 WARN 뒤 빈 안내, 미해결은 §0의 안내다. 구조는 `delegate`의 행 열기·닫기와 `review`의 packet 채우기를 따른다.
- **`cause` 역할(core/agent).**
  - 역할 이름으로 고르는 곳마다 `cause`를 더한다(§1 1-4). 도구는 reviewer의 읽기 도구에 `submit_cause`(`prior` 배열 하나)를 더한 것이다. `terminal`은 `submit_cause`를 받아 `Result.Cause`에 두고, 종료 안내는 `submit_cause`를 가리킨다.
  - 검증은 `validatePrior`의 번호·reason 검사를 `Spec.Cause`(판정할 `fixed` 번호 집합)로 한다. reraise 규칙은 쓰지 않는다.
  - `BuildPacket`의 `cause` 갈래와 helper의 자료·지시 분리는 §0대로 한다.
- **판정 spec(core/engine).** `laneSpec`처럼 만든다.
  - 모델·한도·도구 권한은 reviewer 설정(`agentModel(s, "reviewer")`)에서 온다.
  - run id·events·`ReadOutput`·TempDir·CacheKey(`…/a<n>/cause`)·logger는 판정 run의 것이다.
  - provider 관측은 판정 run id와 `review` stage로 한다. 인증 정지가 implementer가 아니라 reviewer 역할에 걸리게 하려는 것이다.
  - Prior·RoundMessage·Continued·submit hook·lane hook은 비운다.
  - attempt 상태(`a.packet`, `a.priorTarget`, `a.reviewPrior`)는 바꾸지 않는다. packet은 attempt packet의 복사본에서 만든다.
- **lane 재진입.** `laneRestart`는 stage가 `implement`인 자식 run만 적는다.
- **역할 계약.** `roles/cause/agent.md`에는 판정 run의 경계를 적는다.
  - packet의 `fixed` 지적만 판정한다.
  - 원인을 찾으려고 diff 밖 코드(호출 지점·형제 경로·테스트)를 읽는다.
  - 해결 기준은 원인 닫힘이다. reviewer 계약의 fixed 기준과 같은 문장을 쓴다.
  - 새 지적·코드 수정·명령 실행은 하지 않는다.
  - `submit_cause`로 끝낸다.
- **`roles/cause/tools.md`**에는 읽기 도구와 `submit_cause`를 적는다. RoleFiles 계약은 `cause` 문장을 확인한다.


## 3. 하지 않는 것

- Jev 판정. 측정 AUROC 0.60이라 §14 기준(0.9)에 못 미친다.
- 판정에 확률 문턱을 쓰는 것. 결정은 `resolved`다.
- 판정이 쓰는 별도 stage·round·실패 enum, `runs.stage` 변경.
- gate 실패·충돌 round의 원인 판정, 설계 리뷰 수정의 원인 판정, `rejected` 처리의 판정(독립 리뷰가 지금처럼 한다).
- reviewer 계약 변경, 판정 run의 별도 모델·예산 설정(reviewer 설정을 쓴다), 교훈 기록 변경(받아들여진 submit만 쓰는 지금 규칙을 그대로 둔다).

## 4. Task

1. **`cause-submit` — 리뷰 지적을 고친 submit은 받기 전에 원인 판정을 받는다.** §1의 1-1~1-6 전부를 한 Task로 한다. 엔진과 계약이 따로 착륙하면, 그 사이 판정 run이 리뷰 경계가 다른 계약으로 돌기 때문이다.
   - 읽을 DESIGN 절: §1.2, §4.3-2(lane 포함)·§4.7, §5의 runs·예약 Goal, §7.3·§7.6·§7.7·§7.8, §12.
   - 허용 경로: `core/agent/types.go`, `core/agent/finish.go`, `core/agent/loop.go`, `core/agent/maestro.go`, `core/agent/schema.go`, `core/agent/packet.go`, `core/agent/skills.go`, `core/agent/contract_packet_test.go`, `core/agent/contract_submit_contract_test.go`, `core/agent/contract_role_files_test.go`, `core/engine/cause_check.go`, `core/engine/submit_scope.go`, `core/engine/stages.go`, `core/engine/lanes.go`, `core/engine/types.go`, `core/engine/contract_cause_check_test.go`, `core/engine/contracts_test.go`, `roles/cause/agent.md`, `roles/cause/tools.md`, `docs/core/design/01-scope.md`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`.
   - 리뷰 전 필수 검사: §0 확인의 두 명령.
