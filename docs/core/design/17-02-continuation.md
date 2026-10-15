### 17.2 재개와 예산 이월

**관측 (2026-10-06, `core.sqlite3`).** 성공한 implement run 57개는 평균 3.7분·최대 9.8분, 비캐시 입력+출력 평균 528k·최대 3.6M 토큰이다. 지금까지 `interrupted` run은 2개(운영자 재빌드, 각 1.6분·약 72k)뿐이지만 §4.6은 그 attempt 전체를 처음부터 다시 했다. §17.5가 들어오면 `core/**`·`cmd/theora/**`를 바꾼 병합마다 run이 재시작되므로(2일간 merge 31회, 동시 attempt 최대 4) 재시작 비용은 "병합당 진행 중 attempt 전부"가 된다. 재개는 그 비용을 없애기 위한 것이다.

**원칙.** attempt 상태를 새로 저장하지 않는다. 지금 `runs`·`events`·worktree에 있는 것만으로 복원한다. 복원할 수 없으면 §4.6대로 reset한다 (attempt 소모 없음). 재개는 **`theora run` 시작 시** 한 번이며, 그 밖의 시점에 run을 이어 붙이는 경로는 §17.7-4(답을 받은 `ready` Task의 merge 재진입), §17.16(provider 실패 뒤 같은 attempt 재진입), §17.22-9(답을 받은 `ready` Task의 implement 재진입) 셋이다.

**중단 시 남는 것.** Ctrl+C·§17.5의 재시작은 열린 run을 `interrupted`로 닫고(§4.5) Task는 `running`으로 둔다. 프로세스가 죽으면 run은 `running`으로 남는다. 두 경우 모두 worktree·브랜치·`.owner`는 남는다 (`fail`은 `interrupted`에서 worktree를 지우지 않는다). 시작 시 먼저 §4.6처럼 열린 run 전부를 `interrupted`로 닫은 뒤 아래 재진입을 판정한다.

**복원 재료.** 현재 attempt(`tasks.attempt`)의 run 행에서 `stage=maestro`를 제외한 뒤: `base_commit`(prepare, §17.22-2·§17.32-1의 `continue`가 있으면 그 base), `candidate_commit`(마지막 capture 또는 §17.22-2의 merge `continue` candidate — merge 결과는 중첩 gate 검사 뒤 적용; `continue.kind:conflict`·`conflict_unresolved`면 비우고 `previous_candidate`를 기억한다). run result의 `after_abort`가 있으면 그 base·candidate가 `continue`보다 우선한다. `head_sync` note의 outcome이 `merged`면 worktree HEAD와 대조하고 그 `to`·`candidate`로 복원한다. capture result의 `synced`도 base·candidate를 갱신한다. round(가장 최근 run의 `round`; 마지막 merge·capture에 충돌 `continue`가 있거나 merge에 병합 tree `continue`가 있으면 round+1), 마지막 gate 출력·findings·dispositions(gate·review·implement run의 `result`), 질문·답(§4.4의 `note`). worktree 경로·브랜치는 attempt 번호로 결정된다 (§4.3-1). implementer 대화는 가장 최근 implement run의 events에서 복원한다:
1. 그 run의 마지막 `model_request`의 `Items` (요청 직전의 전체 대화. §7.5 축약·§17.4 compaction이 반영된 상태).
2. 그 뒤의 `model_response`가 있으면 그 `Items`를 붙인다.
3. 그 뒤의 `tool_result`를 `call_id`로 짝지어 붙인다. 결과가 없는 `function_call`은 제외한다 (§7.2의 incomplete 처리와 같은 규칙. 실행되지 않은 호출을 응답 없이 되돌려 보내지 않는다. 모델은 필요하면 다시 호출한다).
4. 끝에 user message `# Restart`를 붙인다: "프로세스가 재시작됐다. 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. worktree는 그대로다. `git status`·`git diff`로 확인하고 계속하라." 이 메시지는 §7.2의 RoundMessage 자리에 들어가며 implement 도중 중단을 이어 갈 때만 보낸다. gate·review를 다시 실행한 뒤 fix round로 들어가는 경우(아래 표)는 `# Round n`만 보낸다 (복원한 대화 위에 새 round가 열리는 것이지 중단된 round를 잇는 것이 아니다). 둘을 함께 보내는 경우는 없다. 단, review-fix를 이어 가는 `# Restart` 메시지에는 submit의 disposition 의무 검증을 위해 현재 findings 본문을 함께 붙인다 (`# Round n` 제목은 붙이지 않는다).
implement를 이어 열기 직전에는 §17.32-2의 head sync를 한다. 깨끗하면 새 run의 `base_commit`과 round ≥ 2의 candidate를 갱신하고 `# Restart`에 sync 문장을 붙인다. dirty·pending merge·충돌은 편집과 이전 base를 그대로 둔다. 변경 없는 capture에서 gate 생략은 이 attempt의 같은 candidate에 succeeded gate run이 있을 때만 허용한다. sync된 candidate의 요청 없는 implement는 gate 전 review로 되돌아가지 않고 같은 round를 다시 열어 그 candidate를 gate한다.

`model_request`가 없는 implement run은 대화가 없는 것이다 (아래 표). `continued_from`만 있는 연속 run들도 요청이 없다면 모두 건너뛰어 이 판정을 하며, round 1은 대화와 이월 예산을 초기화하고 round ≥ 2는 그 round를 일으킨 gate·review부터 다시 실행한다.

**재진입 (현재 attempt의 가장 최근 run 기준).**

| 가장 최근 run | 재진입 |
| --- | --- |
| prepare | §4.6 reset (`ready`, attempt 유지). worktree는 지우지 않고 다음 prepare가 §17.22-4로 판정한다 (이어받기 도중 중단이면 그 완결 포함) |
| implement, `model_request` 있음 | 같은 attempt·round의 **새 implement run**(새 `runs.id`)을 복원한 대화를 Prior로 시작한다. result에 `"continued_from": <이전 run id>` |
| implement, `model_request` 없음, round 1 | packet을 다시 채우고(§7.7. prepare의 history와 같은 코드) implement를 처음부터 |
| implement, `model_request` 없음, round ≥ 2 | 그 round를 일으킨 stage부터: 직전 run이 gate면 같은 candidate로 gate 재실행, review면 review 재실행 (아래 두 행). 충돌 continuation이 연 round면 병합·대화·RoundMessage를 result에서 복원하고 round+1 implement로 간다 (§17.32-1) |
| capture | `capture_sync` note가 있는 interrupted run은 §17.32-2대로 같은 round의 새 capture run을 열어 worktree 상태로 durable result(`continue` 또는 `synced`)를 기록한다. 이 경우 아래 HEAD 차이 판정을 쓰지 않는다. 그 밖에는 worktree HEAD가 직전 `candidate_commit`(없으면 `base_commit`)과 다르면 커밋은 이미 됐다 → HEAD를 candidate로 삼고 gate로. 같으면 capture를 다시 한다. 충돌 round에서는 H가 HEAD의 조상이고 `MERGE_HEAD`가 없을 때만 커밋됨이다; 남은 편집은 capture한다. `conflict_unresolved`로 닫힌 capture면 같은 대화·표식 메시지로 round+1 implement를 연다 (§17.32-1) |
| gate (attempt 안) | 같은 candidate로 gate를 다시 실행한다. 실패하면 fix round이며 implementer 대화는 가장 최근 implement run에서 복원한다 |
| review | `model_response`가 있는 review run이면 같은 round의 새 review run이 복원한 대화와 review용 `# Restart`로 이어 간다. 없거나 diff 줄이 다르면 새 reviewer 대화로 다시 한다 (review-continue). packet의 `# Prior findings`는 이전 review run의 `result`와 implement run `result`의 dispositions에서 채운다 |
| merge·capture, `merge_conflict` + `continue.kind:conflict` | base=H·candidate 비움·previous_candidate=C로 복원하고 round+1 implement를 연다. 첫 요청 전 HEAD=C·`MERGE_HEAD` 없음이면 H 병합, 있으면 그대로; 요청이 있던 implement는 §17.2대로 대화를 잇는다 (§17.32-1) |
| merge (안의 gate 포함) | `git merge-base --is-ancestor <candidate> <branch>`가 참이면 병합은 이미 적용됐다 → `merged_commit` = 현재 통합 브랜치 head로 `AttemptMerged`. 거짓이면 §4.3-6을 6-1부터 다시 한다 (integration worktree는 §4.6대로 다시 만든다) |

순서 검사의 `capture → review`는 저장된 capture 결과의 `gate: "absent"` 표식이 있으면 round 1부터 허용한다. `validAttemptStep`(하위 `validStageStep` 호출 전)과 `checkRunLink`는 같은 `captureWithoutGate(prev)` 술어를 쓴다. 표식이 없으면 기존 무변경 review fix 예외 외에는 거부·reset하며, `merge after capture` 규칙은 바꾸지 않는다.

복원 실패(worktree 또는 `.owner`가 없음, 브랜치가 없음, events를 읽거나 파싱할 수 없음, run 행이 §4.3 순서와 맞지 않음)는 WARN(`task`·`attempt`·사유)을 남기고 그 Task만 §4.6 reset이다. 다른 attempt 번호의 worktree는 prepare가 이어받을지 판정하고 이어받지 않을 때만 지운다 (§17.22-4). §17.16의 복원 실패는 reset이 아니라 같은 attempt의 prepare다.

**예산 이월.** §7.6의 예산은 run 단위다. 이어 가는 implement run은 같은 `(attempt, round)`의 앞선 implement run들이 쓴 만큼을 뺀 한도로 시작한다: `MaxTotalTokens − Σ(Input − CachedInput + Output)`, `MaxRunDuration − Σ(마지막 agent 실행 event(`model_request`·`model_response`·`tool_call`·`tool_result`)의 at − started_at)`. 합은 **`model_response` events의 `Usage`** 로 계산하되 provider·모델·계정이 직전 응답(앞 run의 마지막 응답 포함)과 다르면 비캐시 입력을 Σ에서 뺀다 (§17.15-4). 세 값이 없는 이전 event는 비교하지 않고, `Tried`와 `provider_tried` note는 usage 전용이라 Σ에 넣지 않는다. 이어 가는 run의 `PriorTarget`은 Prior를 만든 run의 마지막 응답의 세 값이다 (재시작·fix round 모두). `runs` 컬럼은 프로세스가 죽은 run에서 0이다. 기존 규칙에 따라 앞선 run 중 이어 간 run(`continued_from`이 있는 run)의 첫 응답 `Input − CachedInput`은 아래 규칙대로 그 run의 예산에서도 빠졌으므로 Σ에서도 뺀다 (두 번째 재시작이 첫 재독을 다시 부담하지 않는다). 단, 재시작 뒤 첫 요청은 복원한 대화 전체를 다시 읽고, 캐시가 식었으면 그 입력은 전부 비캐시다 (관측: 같은 프로세스 안에서 gate 뒤 round 2를 이어 간 첫 요청의 비캐시 입력이 p50 66k·p90 80k·최대 97k 토큰, 22건). 이 재독은 Task 탓이 아니므로 **이어 가는 run의 첫 응답은 `Output`만 예산에 더한다** (`Input − CachedInput`은 더하지 않는다. 캐시가 살아 있으면 어차피 0에 가깝다). 사용량 기록(events·`runs` 컬럼·§16.2)은 전액 그대로다. `agent.Spec`에 `Continued bool`을 두고 loop가 첫 응답에서만 이렇게 센다 (§17.4의 compaction 재독도 같은 규칙을 쓴다). 남은 한도가 0 이하면 새 run을 열고 즉시 `budget_exhausted`로 닫는다 (attempt 소모. 정직한 결과다). 같은 round의 review 대화를 이어 가는 run도 같은 식으로 앞선 연속 review run들의 예산을 이월한다 (review-continue). 새 round의 review·gate·merge는 이월하지 않는다 (gate는 자기 timeout이 있다).

**바뀌지 않는 것.** attempt 번호(§4.1), `interrupted`가 attempt를 소모하지 않음(§4.4), 재기동 시 integration worktree 재생성(§4.6), `history`가 `interrupted` run을 `# Previous attempt`에서 건너뜀, provider backoff·auth pause가 메모리에만 있어 재시작 시 초기화되는 것. packet은 prepare에서 한 번 채운다는 §16.7-3의 문장은 재진입 시 다시 채우는 경우(`model_request` 없는 implement, `model_response`가 없거나 복원한 packet의 diff 줄이 다른 review)에 한해 예외이며, 그때는 `goal update`로 바뀐 spec이 쓰인다. provider 실패 run의 history 처리는 §17.16-3이다.

**설계 채팅의 입력 실행 순서.** [chat-experience §§4·8](../../design/chat-experience.md#4-저장-상태큐입력-api)에 따라 후보 조회는 실행권이 아니다. claim의 SQLite writer transaction에서 대화 잠금·미소비 결정·다른 열린 run·우선순위·queue pause·version을 재검사하고 predecessor와 마지막 designer 포인터를 확정한다. 답 공개 뒤 정리가 끝날 때까지 열린 run은 다른 dispatch를 막는다. 재기동은 기존 `resetDesigner`가 열린 run을 interrupted로 닫은 뒤 같은 수용 입력을 새 run에 연결하며, 이미 확정한 predecessor를 다시 만들지 않는다. queued/취소/요청 id는 유지한다. Stop·실패는 대기 큐를 보존하고 pause하며, 미반영 steer는 queued로 남긴다. 새 명시 send/승격만 pause를 푼다. 현재 입력의 기존 provider 재시도 정책과 엔진 중단 후 reset은 유지하되, 그 뒤의 큐는 명시 동작 전 자동 소비하지 않는다. 이어받기·fresh packet은 생성 id 대신 이 실행 chain을 사용한다 ([design-chat-flow §3](../../design/design-chat-flow.md#3-직전-턴을-이어-받는다)).

**§17.5와의 계약.** 재시작하는 쪽이 할 일은 (1) 진행 중 engine을 ctx 취소로 멈추고 30s 안에 돌아오길 기다린 뒤 (2) `run.lock`을 놓고 (3) 같은 인자로 `theora run`을 다시 시작하는 것뿐이다. 재개는 새 프로세스의 시작 절차가 한다. 다른 신호·파일·명령은 없다. 이 절의 테스트에는 §17.2 안의 재시작(프로세스 교체 없이 engine을 멈추고 같은 store로 다시 `Run`)으로 충분하다.

**완료 조건.** `TestE2ERestartContinuesImplement`(implement 도중 중단 → 새 run이 복원 대화와 `# Restart`로 시작, worktree 유지, 한도가 줄어 있음), `TestE2ERestartRedoesGate`, `TestE2ERestartSkipsAppliedMerge`, `TestE2ERestartFallsBackToReset`(worktree 없음 → §4.6), `TestConversationFromEventsDropsUnansweredCalls`, `TestRestartCarriesBudget`(이월 뒤 한도 0 이하 → 즉시 `budget_exhausted`), `TestContinuedRunSkipsFirstInput`(첫 응답의 비캐시 입력은 예산에 안 들고 usage에는 든다). 변경 허용 경로: `core/engine/`, `core/agent/`(`Spec.Continued`와 budget), `core/store/runs.go`·`events.go`(attempt별 run·event 조회가 필요하면), `docs/core/DESIGN.md`(§1.1 마지막 항목, §1.2 표 첫 행, §1.3, §4.6, §7.6, §15의 "재개" 문장을 이 절을 가리키게 고친다), `docs/core/TASKS.md`. 식별자에 `resume`·`recover`·`replay`·`preserved`를 쓰지 않는다 (§3.2).

