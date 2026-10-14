# 교훈은 Jev가 Task에 맞는 유형만 골라 넣는다 (lessons-select)

이 파일이 이 Goal의 설계 정본이다. 초안 `curate-on-merge`(2026-10-12)를 2절로 흡수한다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적.** 사용자 2026-10-13: 교훈 요약은 쌍(지적·해결)이 쌓일수록 커져야 하므로 요약의 크기 상한은 필요 없다 (덩어리별 상한도 두지 않는다). implementer에게는 **Jev가 그 Task에 필요한 유형만 골라** 넣는다. 그리고 curator를 다시 켤 수 있게 한다.

**관측.**

- **curator가 꺼져 있다.** 2026-10-12 반복 실패 때 `roles.curator`를 설정에서 뺐다 (백업 `.theora/config/theora.json.bak-pre-curator-off-20261012`). 쌍 log는 57줄인데 요약 `digest.md`는 `through=20`이라 37쌍이 요약에 없다.
- **실패 원인은 요약 전체 상한 12,000 rune이다.** 지금 요약이 11,812 rune(유형 14개)이라 새 교훈을 더하면 넘는다. 실패한 curate 89건 모두 `invalid digest: exceeds 12000 runes`였다 (모델 출력 약 13.6k).
- **상한 검사가 run이 끝난 뒤에 돈다.** `submit_digest`(`core/agent/loop.go:459` `digestCall`)는 내용을 보지 않고 `digest submitted`로 받고, 엔진이 run 뒤 `writeDigest` → `parseDigest`(`core/engine/lessons.go:115`)에서 버린다. 모델은 너무 길다는 것을 모르고 끝난다.
- **실패가 곧 재시도다.** curate는 tick마다 조건(`curator.go:31` `checkCurator`: log가 `through`보다 20줄 이상 많음)으로 시작하므로 같은 입력으로 약 90 s마다 다시 돌았다 (87회, 회당 입력 약 13k 토큰). `rebuild.go:161` `readWorkersActive`가 curator를 기다려 rebuild 교체가 30분 상한까지 밀렸고 그동안 admit이 막혔다.
- **요약 전체가 매 implement 요청에 붙는다.** `readLessons`(`lessons.go:37`)가 `digest.md` 본문 전체 + `touches`가 맞는 쌍(`selectLessons`, 8,000 rune)을 `Spec.Lessons`로 주고 `core/agent/loop.go:140`이 implementer instructions 끝에 붙인다. 전체 상한은 이 고정 비용 때문에 있었다.
- **유형은 Task 글로 판정하도록 이미 쓰여 있다.** 각 유형은 `## <id> (<count>)`와 `- When:`(Task 글만 보고 판정할 수 있는 조건 하나, 지금 67–141자)·`- Don't:`·`- Fix:` 세 줄이다 (§17.35). 유형 블록은 469–1,213 rune.
- **Jev 유형 선택 측정 (2026-10-10, `.theora/scratch/jev-exp/types.py`).** 116 finding으로 만든 12유형에 Task 글 noul을 물었을 때 pooled AUROC 0.82, p ≥ 0.7에서 Task당 평균 4.3/12 유형으로 실제 finding 유형의 85%를 덮었다. 그때 결론은 "12유형에서는 전부 넣는 것이 낫고 유형이 늘면 Jev 선택이 필요하다"였다. 요약이 상한에 닿은 지금이 그 시점이다. 한계: 표본 안에서 만든 유형(시간 분할 없음), 유형당 양성 1–8개.

### 0.1 후속 라벨 측정 (2026-10-14, jev-cleanup)

최근 Task 70개 × 교훈 유형 18개 = 1,260쌍(sol 라벨, 양성 440), 파일 attempt 39개 × 후보 약 55개를 측정했다. 파일 양성은 round 1 implement 도구 인자의 `.go` 최대 15개, 음성은 그 밖의 무작위 40개이며 도구 호출 성공은 확인하지 않았다.

| 설정 | lessons AUROC | 파일 AUROC | 파일 recall@5 / @10 |
| --- | --- | --- | --- |
| 지금 질문·criteria, 평문 state (운영 블록 예산 미재현) | **0.953** | 0.936 | 0.53 / 0.76 |
| 고친 것 (lessons: 평서문 하나·criteria 없음; 파일: read/change 둘; 필드 객체; 메타 지시 제거) | 0.907 | 0.936 | 0.54 / 0.77 |
| 고친 것 + `work` 영어 번역 (30 Task 부분집합: 0.950 / 0.890 / 0.885) | 0.885 | — | — |

**측정한 문턱.** 교훈 0.7은 precision 0.91 / recall 0.71, 0.6은 0.83 / 0.83(Task당 유형 수 중앙값 5, sol 라벨 6). 파일 0.5는 precision 0.98 / recall 0.37, 0.3은 0.93 / 0.52다. 기존 상수 0.7·0.5와 질문·criteria·state 형식·언어를 유지한다. 최적값이나 보정된 정확도라고 주장하지 않는다.

**한계.** 현재 질문 변형은 운영 블록별 예산·findings 블록을 재현하지 않고 문자열을 6,000자에서 잘랐다(findings는 표본에서 비었다). lessons 변형은 평서문 하나·criteria 제거이지 조건 둘 분리가 아니며 파일만 read/change 둘로 분리했다. 재측정은 [평가 절차 §0](../evaluation/jev-selection.md#0-2026-10-14-라벨-측정)의 운영 스크립트 `.theora/evidence/jev-cleanup/measure.py`와 별도 승인 경계를 따른다. Jev 83~87%, sol 91~100%로 선택된 넓은 When 유형 셋은 curator 후속이며, 엔진에 always 규칙을 추가하거나 교훈 선택을 바꾸지 않는다 ([jev-cleanup §2-1](jev-cleanup.md#2-1-lessons-선택은-바꾸지-않는다)).

**결정.**
1. 요약의 크기 상한을 모두 없앤다: 전체 12,000 rune, 유형 수 16, 그리고 유형·안내·`When`별 상한도 두지 않는다 (사용자 2026-10-13). 요약은 쌓이는 대로 커지고, implementer에게 가는 크기는 4항의 선택과 5항의 fallback이 정한다.
2. `submit_digest`가 제출 때 첫 줄 형식·UTF-8·`through`를 검사하고, 틀리면 이유를 tool 결과로 돌려줘 모델이 같은 run 안에서 고친다. run 뒤 엔진 검사는 그대로 둔다.
3. curate는 Task 병합으로 쌍이 기록된 직후 한 번만 시작한다. 실패는 run 행에 남기고 다시 시도하지 않는다. rebuild 교체는 curator를 기다리지 않는다.
4. implement attempt의 prepare에서 Jev가 유형마다 "이 Task가 `When`에 해당하는가"를 noul로 판정하고, p ≥ 0.7인 유형만 p 내림차순으로 넣는다. 안내 문단은 늘 넣는다. `touches`가 맞는 쌍은 지금처럼 더한다.
5. Jev가 꺼져 있거나 실패하면 count 내림차순으로 유형을 12,000 rune까지 넣는다 (지금과 같은 크기의 고정 fallback; 실패해도 attempt를 막지 않는다).
6. 판정은 고정 규칙(임계 0.7)이다. LLM이 임계·개수를 정하지 않는다.
7. Jev `choice`는 쓰지 않는다. `choice`는 후보 중 하나와 그 확신도를 돌려주는 단일 선택이라(2026-10-10 `types.py` 56–57행: finding 하나의 유형 분류에 썼다) Task 하나에 여러 유형(측정 평균 4.3개)을 고를 수 없고, 클라이언트 경로도 jev-usage(G-122 `drop-choice`)에서 지웠다. 유형마다 독립된 예·아니오 확률을 주는 `noul`이 여러 개 고르기에 맞는다 (같은 요청 한 번에 묶여 간다).

## 1. 요약 형식과 제출 때 검사 (`digest-check`)

1. **형식 검사** (`core/engine/lessons.go`): `parseLessonsFormat`의 12,000 rune 검사를 없앤다. 크기 검사는 어디에도 두지 않는다. 첫 줄(through 표식)·UTF-8 검사는 그대로다. `lessonsMaxRunes` 상수는 3절 fallback의 상한(12,000)으로 이름을 바꿔 남긴다 (예: `lessonsFallbackRunes`).
2. **제출 때 검사** (`core/agent`): `agent.Spec`에 `CheckDigest func(string) error`를 둔다. `digestCall`은 `CheckDigest`가 있으면 `submit_digest` 내용을 검사하고, 오류면 `submit_digest rejected: <오류>. Fix it and call submit_digest again.`을 tool 결과로 돌려주고 run을 끝내지 않는다. 거절한 마지막 내용은 `Result.RejectedDigest`(새 필드, 제출 성공 표시 아님)에 남기고, `runCurator`는 실패로 닫을 때 `Result.Digest`가 없으면 그것을 결과의 `digest`로 쓴다 (실패 run 행에 받은 본문이 남는 지금 규칙 유지). 엔진(`runCurator`, `core/engine/curator_spec.go:17`)은 `CheckDigest`에 `through`가 `batch.through`와 같은지와 1항의 형식 검사(첫 줄·UTF-8)를 넣는다 (10-12 루프 원인이던 크기 초과는 1항으로 사라지고, 남는 거절 사유는 through 불일치·형식 오류다). 반복 거절의 끝은 기존 run 예산(§7.6)이다.
3. **tool 설명** (`core/agent/schema.go:12`): `Return the complete new digest, with the input's last log line as through.`
4. **계약** (`roles/curator/agent.md`): 24·26행의 "16 types and 12,000 characters" 문장을 지우고 (크기 상한 없음), 제출이 거절되면 이유대로 고쳐 다시 제출하라고 적는다. `When`은 Task 글만 보고 참·거짓을 판정할 수 있는 조건 하나라는 기존 규칙을 유지하고, 이 문장이 Jev의 유형 선택 질문이 된다고 한 줄 더한다.
5. **문서**: `docs/core/design/17-35-lessons.md` 31행의 "전체 12,000자(rune) 이하, 유형 16개 이하"와 32행의 12,000자 문장을 "크기 상한 없음"으로 바꾸고, `docs/design/p2-goal-branch.md` 7-2(92행)의 "12,000자 상한"·"12,000자 안인지" 문장을 같게 고친다.
6. **테스트**:
   - `TestDigestHasNoSizeLimit` (`core/engine/lessons_test.go`): 30,000 rune 요약(안내·유형 하나가 각각 12,000 rune을 넘는 경우 포함)이 통과하고, 첫 줄이 틀린 요약은 여전히 오류다.
   - `TestSubmitDigestRejectedThenAccepted` (`core/agent`): `CheckDigest`가 첫 내용을 거절하면 tool 결과가 `submit_digest rejected:`로 시작하고 run이 이어지며, 두 번째 제출이 받아들여져 `Result.Digest`가 두 번째 내용이다. 거절만 되고 예산이 끝나면 `Result.Digest`는 nil이고 `Result.RejectedDigest`가 마지막 거절 내용이다.
   - `TestCuratorKeepsRejectedDigest` (`core/engine/curator_test.go`): 거절만 되다 끝난 curate run의 결과 `digest`가 마지막 거절 내용이다.
   - 기존 `lessons_size_test.go`·`lessons_test.go` 110–111행·`curator_test.go` 127·258–263행·`core/policy/lessons_test.go`의 12,000 단언은 새 규칙(크기 상한 없음, fallback 12,000)에 맞게 고친다.

**완료 조건.** gate exit 0. 위 테스트 통과. 변경 허용 경로: `core/engine/lessons.go`, `core/engine/curator_spec.go`, `core/engine/lessons_test.go`, `core/engine/lessons_size_test.go`, `core/engine/curator_test.go`, `core/agent/types.go`, `core/agent/loop.go`, `core/agent/schema.go`, `core/agent/`의 `_test.go`, `core/policy/lessons_test.go`, `roles/curator/agent.md`, `docs/core/design/17-35-lessons.md`, `docs/design/p2-goal-branch.md`. touches: `core/engine/lessons.go`, `core/engine/curator_spec.go`, `core/agent/loop.go`, `core/agent/schema.go`, `roles/curator/agent.md`, `docs/core/design/17-35-lessons.md`. deps: 없음.

## 2. curate는 병합 뒤 한 번만 (`curate-on-merge`)

1. **알림.** `Engine`에 버퍼 1인 `curateDue chan struct{}`를 둔다 (`New`, `core/engine/types.go:230`에서 만든다; §3.2는 mutex·context·채널만 허용한다). `merge`(`core/engine/merge.go:24`)는 `mergeLocked`가 돌아온 뒤 — 즉 `mergeMu`를 푼 뒤 — `err == nil`이고 `a.merged != ""`이면(= `recordLessons`가 돈 경우, `merge.go:56–58`) 막히지 않게 `curateDue`에 보내고 `e.Wake()`를 부른다. 쌍이 0개였거나 기록이 실패(WARN)해도 보낸다 (판정은 2항). `mergeLocked`를 부르는 곳은 `merge` 하나다.
2. **소비.** tick의 `checkCurator` 호출 자리(`core/engine/scheduler.go:42`)는 `curateDue`에서 막히지 않게 받았을 때만 지금 `checkCurator` 본문(역할 설정·`ancillary`·`canStart`·`mergeMu.TryLock`·`curatorInput`·20쌍 기준·run 시작)을 돈다. `mergeMu.TryLock`이 실패하면(다른 병합이 쥐고 있음) 알림을 막히지 않게 다시 넣고 돌아온다 — 아직 아무 run도 시작하지 않았으므로 재시도가 아니라 알림 보존이다. 그 밖의 조건(역할 없음·`canStart` 거짓·20쌍 미만·curate가 이미 돎·입력 오류)이면 알림을 버리고 돌아온다 (다음 병합이 다시 보낸다). 순서: tick은 `e.mu`를 쥔 채 `mergeMu.TryLock`만 하고(지금과 같다) 병합 쪽은 `mergeMu`를 쥔 채 `e.mu`를 잡지 않는다.
3. 실패 처리는 바꾸지 않는다 (run 행의 `failure`·`reason`·digest). 시작한 run의 재시도·backoff는 없다. 프로세스 재시작 뒤 알림은 비어 있다.
4. `readWorkersActive`(`core/engine/rebuild.go:161`)에서 `e.curator != nil`을 뺀다. 교체로 끊긴 curate는 `resetCurator`가 `interrupted`로 닫는다. 정지 때 cancel(`scheduler.go:321`)은 그대로다.
5. 문서: `docs/design/p2-goal-branch.md` 7-2의 시작 조건을 "Task 병합으로 쌍이 기록된 직후 한 번: `roles.curator`가 있고, `log`가 `through`보다 20줄 이상 많으며, curate run이 돌고 있지 않으면"으로, 실패 문장을 "틀리면 쓰지 않고 run을 실패로 닫는다 (사유와 받은 본문은 run 행에 남는다. 다시 시도하지 않으며 다음 병합이 새 쌍과 함께 다시 부른다)"로 바꾼다.
6. 테스트: `TestE2ECurateStartsOnlyAfterMerge`(log를 20줄 이상 미리 채워도 병합 전엔 curate run이 없고, 병합 뒤 정확히 하나), `TestCurateNoticeKeptWhileMergeHeld`(알림이 있는 상태에서 `mergeMu`를 테스트가 쥐고 tick → run 없음·알림 남음; 풀고 tick → run 하나; 그 run이 실패해도 다음 tick들은 run을 만들지 않는다), `TestE2ECurateFailureIsNotRetried`(거절을 끝까지 고치지 않는 curator — run 예산 소진 — 뒤 tick을 여러 번 돌려도 두 번째 run이 없고, 다음 병합 뒤 하나 더), `TestRebuildSwitchIgnoresCurator`(curate가 도는 중에도 교체가 미뤄지지 않고 그 run은 `interrupted`). 기존 `TestCuratorStartsAfterFinishedBatches`·`TestCuratorWaitsForRunningReview` 등 tick 시작을 전제한 테스트는 병합을 거치도록 고친다.

**완료 조건.** gate exit 0. 위 테스트 통과. 변경 허용 경로: `core/engine/curator.go`, `core/engine/scheduler.go`, `core/engine/rebuild.go`, `core/engine/merge.go`, `core/engine/types.go`, `core/engine/curator_test.go`, `core/engine/`의 `rebuild_*_test.go`, `docs/design/p2-goal-branch.md`. touches: `core/engine/curator.go`, `core/engine/scheduler.go`, `core/engine/rebuild.go`, `core/engine/merge.go`. deps: `digest-check` (같은 `curator_test.go`·`p2-goal-branch.md`).

## 3. Jev가 유형을 고른다 (`lessons-pick`)

1. `readLessons`(`core/engine/lessons.go:37`)에서 스냅샷이 없고 `a.stage == "prepare" && a.runID != 0`일 때만 Jev로 고른다. 스냅샷이 없는데 prepare가 아니면(스냅샷 note 쓰기는 best-effort이고, 재시작은 stage·run id 없이 `taskPacket`을 부르며 `Reset`은 `e.mu`를 쥔다, `restart.go:84`·`106`, `reset.go:21`) Jev를 부르지 않고 3항의 count 순 fallback을 쓴다 (사유 `not_prepare`). prepare에서는: 요약 본문을 안내 부분(첫 `## ` 앞)과 유형 블록으로 나누고, 유형마다 `codex.JudgeQuestion{ID: <type id>, Instructions: "Does this Task match this condition? " + <When>, True: "matches", False: "does not match"}`를 만든다. `e.judgeCall(ctx, "lessons", …)`으로 `Nouls(ctx, "# Task\n"+<Task spec 앞 6,000 rune>, questions)`를 한 번 부른다 (Goal spec은 넣지 않는다: Goal spec이 길면 Task 글이 잘려 같은 Goal의 Task가 모두 같은 입력이 된다. 2026-10-10 측정과 `relevantAnswers`(`relevant.go:182`)도 Task 글만 쓴다) (관련 파일 고르기 `relevantAnswers`, `relevant.go:181`과 같은 제한: 60 s, 월 상한, `judge_usage` 행).
2. 고르기: p ≥ 0.7인 유형을 p 내림차순(같으면 count 내림차순, id 오름차순)으로. 안내 부분 + 고른 블록이 본문이다. 고른 유형이 없으면 안내 부분만이다. `touches` 쌍 섹션은 지금처럼 뒤에 붙는다.
3. fallback: Jev가 꺼져 있거나(`judgeReady` 거짓) 오류·시간 초과·답 누락이면 유형을 count 내림차순(같으면 id 오름차순)으로 안내 부분과 합쳐 `lessonsFallbackRunes`(12,000)를 넘지 않는 데까지 넣는다 (안내 부분만으로 12,000을 넘으면 안내 부분 앞 12,000 rune만 넣는다; 넘는 유형은 건너뛰고 다음 유형을 본다). 그리고 WARN `lessons judge skipped`(task·run·reason) 한 줄. attempt는 계속한다.
4. **판정 용도 `lessons`.** `judge_usage.purpose`의 CHECK(`core/store/schema.sql:61`)는 `relevant_files`·`curator`만 허용하고 기록 실패는 WARN뿐이라(`judge_usage.go:48`) 그대로면 사용량·월 상한에서 빠진다. `schema.sql`의 CHECK에 `lessons`를 더하고, 이미 있는 DB는 `rebuildEdges`(`core/store/edges_rebuild.go:16`)와 같은 방식으로 표를 다시 만들어 행을 보존한다 (`store.go`의 열기 순서에 한 줄, 이미 `lessons`를 허용하면 아무것도 안 한다). `docs/core/design/05-storage.md`의 `judge_usage` 정의와 99행 설명에 `lessons`(prepare run 하나에 한 행)를 더한다.
5. 기록: prepare note `lessons_given`에 `types`(넣은 유형 id 순서), `scores`(유형 id → p, 판정했을 때), `fallback`(사유 또는 빈 값)을 더한다. 기존 `digest`·`pairs`와 `lessons_text` 스냅샷 규칙(한 attempt 안에서 바뀌지 않음)은 그대로다.
6. 문서: `docs/core/design/17-35-lessons.md`의 결정 1("전부 넣는다")과 17.35-1 읽기 문장을 이 절로 바꾸고, `docs/design/jev-usage.md`가 미룬 "Jev로 … 유형 조건 noul" 항목(92행)은 이 Goal이 한다고 `docs/core/design/17-35-lessons.md`에 적는다 (jev-usage 파일은 고치지 않는다). `docs/core/design/17-44-judge-switch.md`에 Jev가 꺼지면 교훈은 count 순 fallback이라고 한 문장.
7. 테스트 (`core/engine/lessons_pick_test.go`, 새 파일, `t.Parallel()`):
   - `TestLessonsPickByJudge`: 유형 셋의 요약과 p {a: 0.9, b: 0.5, c: 0.75}를 돌려주는 가짜 Judge → 본문이 안내 + a + c 순이고 b가 없으며, note `types` [a c]·`scores`가 있고 `judge_usage` 행이 `purpose='lessons'`로 하나.
   - `TestLessonsPickFallback`: Judge 꺼짐 → count 순으로 12,000 rune 안까지, note `fallback`과 WARN. Judge 오류도 같다.
   - `TestLessonsPickUsesTaskText`: 6,000 rune보다 긴 Goal spec 아래 서로 다른 두 Task의 판정 입력이 각 Task spec으로 시작하고 Goal spec을 담지 않는다.
   - `TestJudgeUsageLessonsPurpose` (`core/store`): 새 DB와, `lessons`를 허용하지 않는 옛 CHECK로 만든 DB를 열면 둘 다 `purpose='lessons'` 행을 쓸 수 있고 옛 행은 그대로다.
   - `TestLessonsPickOutsidePrepare`: 스냅샷 note가 없는 attempt를 재시작 경로(stage 없음)로 읽으면 Judge 호출이 0이고 count 순 fallback 본문이다.
   - `TestLessonsPickSnapshot`: 같은 attempt의 다음 round·재시작은 Judge를 다시 부르지 않고 prepare note의 본문을 쓴다.
   - 기존 `TestLessonsReadFromBaseCommit`·`TestLessonsAppendedToImplementerInstructions` 통과 (기대값이 "전부"를 전제하면 Judge 꺼짐 fallback으로 맞춘다).

**완료 조건.** gate exit 0. 위 테스트 통과. 변경 허용 경로: `core/engine/lessons.go`, `core/engine/lessons_pick_test.go`, `core/engine/lessons_test.go`, `core/engine/stages.go`, `core/store/schema.sql`, `core/store/store.go`, `core/store/judge_usage.go`, 새 `core/store/judge_usage_rebuild.go`, `core/store/judge_usage_test.go`, `docs/core/design/05-storage.md`, `docs/core/design/17-35-lessons.md`, `docs/core/design/17-44-judge-switch.md`. touches: `core/engine/lessons.go`, `core/store/schema.sql`, `core/store/store.go`, `docs/core/design/05-storage.md`, `docs/core/design/17-35-lessons.md`, `docs/core/design/17-44-judge-switch.md`. deps: `digest-check` (같은 `lessons.go`).

## 4. 착륙 뒤 운영

1. `roles.curator`를 백업에서 되돌린다. 다음 병합에서 37쌍 이상이 한 번에 요약된다.
2. 측정 (운영 세션, 새 prepare 30개 뒤): 넣은 유형 수(평균·분포), 교훈 본문 크기, Jev 호출 시간·`judge_usage`, fallback 수. 덮음 비율은 오프라인으로 잰다: 그 attempt들의 review finding마다 그 attempt가 받은 판의 digest(prepare note `lessons_given.digest`의 through가 지금 `digest.md`의 through와 같으면 `digest.md`, 아니면 보관본 `digest-<through>.md`; digest 없이 받은 attempt는 따로 센다)의 유형 하나로 분류하고(운영 세션이 sol로, 유형 제목과 `Merged` id를 같은 유형으로 본다), 그 유형이 note `types`에 있었는지 센다. 쌍과 curator 출력에는 finding→유형 대응이 없으므로 이 분류가 필요하다. 2026-10-10의 85%와 같은 계산(round 1 finding만, Task마다 서로 다른 유형으로 줄여 덮인 유형의 비율을 구한 뒤 Task 평균, `.theora/scratch/jev-exp/types.py` 69·98행)으로 비교하고, finding 하나하나의 덮음 비율은 따로 적는다. 임계 0.7은 그 결과로만 바꾼다.

## 5. 하지 않는 것

- reviewer에게 교훈 넣기 (지금도 implementer만).
- 쌍 고르기(`selectLessons`, touches 경로)를 Jev로 바꾸기. 카드 직접 검색은 2026-10-10 측정에서 약했다 (recall@5 0.34).
- 유형 수 상한·임계값을 LLM이 정하기.
- 실패한 curate를 모아 다시 돌리는 장치.

## 6. Task 요약

| id | 종류 | production 줄 | deps |
|---|---|---|---|
| `digest-check` | 엔진 + agent + 계약 | 약 60 | — |
| `curate-on-merge` | 엔진 | 약 30 | `digest-check` |
| `lessons-pick` | 엔진 + store | 약 130 | `digest-check` |
| `goal-review` | (엔진이 붙인다) | | 전부 |

- `digest-check` brief — 왜: 교훈 요약 전체 상한 12,000 rune에 닿아 curator의 모든 출력이 run 뒤에 버려졌고(89회) 모델은 이유를 모른다. 무엇을: 요약 크기 상한을 모두 없애고 `submit_digest`가 제출 때 through·형식을 검사해 거절 이유를 돌려준다. 어떻게: `parseLessonsFormat`의 크기 검사 삭제, `agent.Spec.CheckDigest`, tool 설명·curator 계약·설계 문장.
- `curate-on-merge` brief — 왜: curate가 tick마다 같은 입력으로 다시 돌아 실패를 87번 반복했고 rebuild 교체가 그것을 기다렸다. 무엇을: 병합으로 쌍이 기록된 직후 한 번만 시작하고 실패는 다시 시도하지 않으며 rebuild는 curator를 기다리지 않는다. 어떻게: `mergeMu`를 푼 뒤 보내는 버퍼 1 채널 `curateDue`와 `Wake`, `readWorkersActive`에서 curator 제외.
- `lessons-pick` brief — 왜: 요약 전체를 모든 implement 요청에 붙이므로 쌍이 쌓일수록 고정 비용이 커진다. 무엇을: prepare에서 Jev가 유형마다 `When` 해당 여부를 판정해 p ≥ 0.7인 유형만 넣고, Jev가 안 되면 count 순 12,000 rune fallback. 어떻게: `readLessons`의 유형 분할·Task 글로 `Nouls` 한 번·note 기록, `judge_usage` 용도 `lessons` 마이그레이션.
