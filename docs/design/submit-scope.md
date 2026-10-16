# 제출 전에 변경 근거 누락을 알린다 (submit-scope)

구현 AI가 리뷰 전에 범위 밖 변경의 근거 누락을 확인하고 보완하거나 불필요한 변경을 되돌릴 기회를 얻는다.

## 0. 결과

- 원래 요청: retro 카드 R4807.1의 반복적인 파일별 변경 근거 누락을 상담하고 개선 초안을 만든다.
- 사용자 결정: 누락이 있으면 첫 제출을 돌려보내 구현 AI가 확인하게 한다. 필요한 변경이면 근거를 보완하고, 불필요하면 자신의 변경을 되돌린다. 설명의 타당성은 기존 리뷰어가 코드와 함께 판단한다. 새 검토 역할이나 사람의 추가 확인 단계를 만들지 않는다.
- 결과: 구현 AI는 리뷰에 제출하기 전에 실제 범위 밖 변경의 근거 누락을 안내받아, 필요한 변경의 근거를 보완하거나 불필요한 변경을 되돌릴 기회를 얻고, 최종 타당성 판단은 기존 리뷰어가 맡는다.
- 확인 기준: 누락 파일명이 첫 submit의 비종료 결과에 나타난다. 근거를 보완하거나 해당 변경을 되돌리면 누락 대상에서 빠진다. 허용 범위 안·근거 있음·allowed 없음은 불필요하게 막지 않는다. spec 명시적 예외는 안내 뒤 기존 리뷰로 진행하며 같은 후보의 같은 누락으로 반복 차단하지 않는다. 제출된 adjacent는 저장된 run 결과와 재시작 뒤 reviewer packet에도 남는다. 설명을 적었다고 자동 승인하지 않는다.
- 운영 확인: 적용 commit 이후 처음 시작한 Task attempt의 안내 tool_result, 다음 제출의 adjacent 및 summary, 실제 candidate diff, 리뷰의 같은 누락 지적과 리뷰 회차를 함께 관찰한다. 적용 전후 표본의 Task·attempt·run id와 관측 기간을 기록하며 전체 리뷰 회차와 누락 때문에 추가된 회차를 구별한다. 감소율·시간·토큰 절감치를 약속하지 않는다.

## 1. 부족한 것

1-1. **입력 검사는 있으나 최종 변경 대조가 없다.** submit은 인자 검증 → CheckSubmit → 성공 종료이며, validateAdjacent는 개수·빈 값·rule·중복만 본다 (`core/agent/finish.go:15–28`, `core/agent/finish.go:122–139`). 기존 형식 검사는 유지하고 누락 안내만 더한다.

1-2. **검토 직전에는 실제 파일 목록이 있지만 제출 시점에는 아직 commit이 없다.** 리뷰는 base와 candidate의 ChangedFiles를 읽어 CoversPath로 범위 밖 목록을 만든다 (`core/engine/stages.go:541–562`, `core/graph/spec.go:367–375`). capture는 제출 뒤 실제 index에 add -A하고 commit한다 (`core/engine/stages.go:258–303`, `core/gitops/changes.go:34–57`). 제안: commit 없이 같은 add -A 결과의 tree와 파일 목록을 얻는다. 임시 index 패턴은 기존 Salvage에서 재사용하되, HEAD로 초기화하는 기존 방식 대신 현재 실제 index를 복사하여 이미 stage된 파일도 정확히 반영한다 (`core/gitops/changes.go:60–98`).

1-3. **안내를 받은 뒤 다시 생각할 실행 경계와 반복 억제가 없다.** CheckSubmit은 현재 전역 예산 파일 검사에만 연결된다 (`core/engine/stages.go:110`, `core/engine/line_scope.go:12–41`). 비종료 tool 결과 뒤에는 같은 응답의 다음 호출도 계속 실행한다 (`core/agent/loop.go:321–349`). 안내 뒤 같은 응답에 있던 두 번째 submit이 즉시 통과하면 보완 기회가 없으므로, 안내 결과를 저장하고 응답의 남은 호출을 버린 뒤 다음 모델 응답을 받아야 한다.

1-4. **반복 억제에 쓸 영속 자료는 이미 있다.** tool 결과는 codex.Item으로 저장한 뒤 다음 요청에 넣으며 Sink 실패는 실행 실패로 돌려준다 (`core/agent/loop.go:375–408`, `core/engine/stages.go:118–123`). 같은 Task의 Runs·Events 조회도 있다 (`core/engine/budget.go:93–105`). 재시작 대화는 저장된 요청과 후속 event로 조립된다 (`core/engine/conversation_events.go:17–56`). 제안: 별도 표나 승인 필드 대신 엔진이 생성한 submit 안내 tool_result만 반복 억제의 근거로 쓴다.

1-5. **리뷰 전달·재시작 보존은 재사용 대상이다.** packet은 근거 없음·규칙 밖·파일별 근거를 구별하고, 파일 대응은 현재 정확한 경로 문자열 일치다 (`core/agent/packet.go:102–119`, `core/agent/packet.go:144–168`). restart는 저장된 Adjacent를 다시 submit에 넣는다 (`core/engine/restart_runs.go:203–205`). 저장 결과와 capture/gate/review 재시작 검증도 존재한다 (`core/engine/task_allowed_test.go:70–80`, `core/engine/task_allowed_test.go:85–145`). 안내 후 보완·되돌림·예외 제출에서 이 경로가 유지되는지는 새 테스트가 필요하다.

1-6. **쓰는 즉시 알리는 규칙과 제출 대조의 역할을 구분해야 한다.** 기존 규칙은 성공한 쓰기에 run당 한 번 안내하며 submit 근거 대조는 하지 않는다 (`docs/core/design/17-28-babysitter.md:111–115`; 기존 Goal `babysitter-remove`의 `rule-notices` Task: `docs/design/babysitter-remove.md:86–90`). implementer는 현재도 자신의 우발적 변경만 제거하고 파일별 adjacent를 적도록 되어 있다 (`roles/implementer/agent.md:50`, `roles/implementer/agent.md:62–66`). 새 안내는 이 규칙을 대체하지 않는다. 카드의 리뷰 4·3·5회와 누락 반복은 첨부 기록이며 원본 운영 run은 이번 설계에서 확인하지 않았다. 수치의 인과관계와 개선 효과는 미검증이다.

## 2. 제출할 변경의 스냅샷

### 2.1 소유권과 계약

`core/gitops/submit_tree.go`에 `Repo.SubmitTree(ctx, worktree, base) (tree string, files []string, err error)`를 둔다. 소비자인 engine의 기존 Git interface에 같은 메서드를 더한다. RepoGit의 embedding을 그대로 쓰며 engine에서 gitops.Open이나 구체 타입 단언으로 우회하지 않는다. 이 메서드는 미제출 변경을 식별하는 데 필요한 작은 Git 계약이며, 새 agent tool이 아니다.

1. 기존 commitID와 taskTree로 base 형식 및 소유 Task worktree를 검증한다.
2. Git의 `rev-parse --path-format=absolute --git-path index`로 실제 index 위치를 얻는다. 저장소 `.theora/` 아래 호출별 임시 디렉터리를 만들고 실제 index 내용을 임시 index로 복사한다. 원래 index가 없으면 임시 index도 없는 상태에서 시작한다. 다른 읽기 오류를 빈 index로 취급하지 않는다.
3. 기존 Git 실행기의 환경 정리·공유 잠금·취소 경계를 쓰며 `GIT_INDEX_FILE`만 임시 index로 지정하여 `add -A` → `write-tree`를 실행한다. 실제 index, HEAD, branch, 작업 파일, MERGE_HEAD는 바꾸지 않는다. Git object 생성은 허용하지만 commit·ref를 만들지 않는다.
4. 그 tree에 대해 기존 ChangedFiles(base, tree)의 `--no-renames -z` 대조를 재사용한다. 삭제와 이름 변경의 양쪽 경로, 추적되지 않은 비무시 파일, 이미 stage된 무시 파일을 capture와 같은 의미로 포함한다. 경로 목록은 정렬·중복 제거하며 빈 변경도 성공 결과다.
5. 정상·오류·취소 모두 임시 파일을 정리한다. 정리 실패도 오류에 합친다. Git 출력 제한 초과를 빈 목록으로 취급하지 않는다. 기존 실행기는 잘린 출력을 오류로 반환한다 (`core/gitops/repo.go:219–227`).

실제 index 사본을 사용하는 이유는 HEAD만으로 시작하면 force-stage된 무시 파일 등을 놓칠 수 있기 때문이다. temp index 처리 외에 기존 Salvage나 Capture를 재구현·리팩터링하지 않는다. submit 스냅샷부터 capture까지 같은 Task worktree의 writer는 기존 엔진 흐름 하나다. 서로 다른 Task는 별도 worktree와 임시 index를 쓴다. 사람이 같은 worktree를 동시에 편집하는 것은 지원하지 않으며, 최종 reviewer는 언제나 실제 capture된 candidate를 다시 대조한다.

### 2.2 수치와 비용

새 개수·시간 상한은 두지 않는다. adjacent 최대 50개, allowed 최대 100개, tool 출력 64 KiB는 기존 계약을 유지한다. Git 출력 상한도 기존 실행기 규칙을 따른다. 추가 비용은 allowed가 있는 유효한 implementer submit마다 로컬 Git 스냅샷을 만드는 비용과 최초 누락 안내 후 모델 응답이다. 측정된 지연이나 토큰 비용은 아직 없다. tree id는 내용 식별용이지 변경 승인 표식이 아니다.

## 3. 누락 대조와 한 번의 보완 기회

### 3.1 Agent 종료 경계

`Spec.CheckAdjacent func(Submit) (string, error)`를 추가한다. engine이 필요한 Git·store 문맥을 closure로 소유한다. 기존 CheckSubmit의 서명과 예산 검사는 바꾸지 않는다.

순서: decodeArguments → validateSubmit(기존 adjacent·dispositions 포함) → CheckSubmit → implementer에만 CheckAdjacent → submit 성공. CheckAdjacent가 nil이면 기존 동작이다.

- 빈 문자열·nil: 제출을 수락한다.
- 비어 있지 않은 안내·nil: Result.Submit을 설정하지 않고 비종료 submit tool_result로 돌려준다. 같은 응답의 뒤 호출은 기존 dropCalls로 대화에서 제거하고 실행하지 않는다. 다음 provider 요청이 안내 결과를 포함해야 한다. 다른 Task·stage·round를 만들지 않는다.
- 오류: 제출을 수락하지 않고 기존 submit rejected 경로로 원인 맥락을 돌려준다. 오류를 안내 성공으로 기록하지 않는다. 자동 재시도·무진전 초기화·예산 초기화를 넣지 않는다.

loop의 해당 응답 중단 표식은 메모리상 제어용일 뿐 반복 억제의 정본이 아니다. 안내를 받았다고 루프가 성공 종료되거나 capture가 시작되어서는 안 된다.

### 3.2 Engine의 대조

`core/engine/submit_scope.go`가 구현한다. stages.go는 role이 implementer이고 Task.Allowed가 비어 있지 않을 때만 callback을 연결한다. allowed가 없으면 touches나 spec 산문으로 임의 추정하지 않고 스냅샷·조회도 생략한다.

- SubmitTree의 파일을 `graph.CoversPath(a.task.Allowed, file)`로 분류한다. 구현 AI가 주장한 변경 파일 목록은 쓰지 않는다.
- 범위 밖 파일 중 제출된 adjacent에 `entry.File == file`이 없는 파일만 누락이다. 현재 reviewer와 같은 정확한 경로 대응을 사용한다. 입력 형식 검사는 이미 끝났으므로 빈 근거·중복·잘못된 rule은 여기까지 오지 않는다.
- 항목이 있지만 rule의 적용 범위가 틀렸거나 내용이 부실한 경우는 **누락이 아니라 검토할 근거**다. 기존 reviewer의 §3.5 판정을 유지하며 이 점검이 승인하지 않는다.
- 누락이 없으면 즉시 수락한다. 불필요한 자신의 변경을 되돌린 경우 스냅샷에서 해당 파일이 없어졌음을 기준으로 한다.
- spec의 명시적 예외를 기계적으로 해석하지 않는다. 첫 안내 후 summary에 해당 파일과 spec 근거를 남기고 다시 제출할 수 있다. 이 경우에도 reviewer packet은 기존 대로 근거 없음과 summary를 제공한다. notes는 reviewer에게 가지 않으므로 예외 설명의 경로로 쓰지 않는다.

### 3.3 안내 내용과 반복 억제

동일성 키는 `(base, tree, 정렬한 allowed, 정렬한 누락 파일)`의 JSON을 SHA-256으로 계산한다. 조회 범위는 같은 Task·attempt의 implement run 전체이며 round가 바뀌어도 키가 같으면 반복 안내하지 않는다. 다른 Task·attempt에는 적용하지 않는다. base·tree·allowed·누락 집합이 달라지면 새 점검이다. 내용 A → B → A로 돌아와도 A의 저장된 안내는 다시 보내지 않는다. 경로만 같은 다른 내용은 tree가 달라 구별한다.

엔진이 만든 안내의 첫 줄은 `submit scope notice: <key>`로 고정한다. 뒤에 아직 미제출임, 누락 파일 목록, 필요한 변경은 adjacent 보완·자신의 불필요한 변경은 되돌림·spec 예외는 summary에 근거 기록, 재제출 후 최종 판단은 reviewer라는 뜻을 담는다. 파일명은 JSON 문자열 인코딩으로 표시하여 줄바꿈 파일명이 안내 구조를 흉내 내지 못하게 한다. 근거 문장을 자동 생성하지 않는다.

알림 본문은 영어를 유지하며 같은 응답의 나머지 호출이 버려졌음을 말한다. finding이 아니므로 dispositions에 넣지 않고 쓰기 때의 Direction check를 대신하지 않으며, 범위 문제를 숨기려 설명을 지우지 말라고 안내한다. 근거가 비어도 재제출이 리뷰로 갈 수 있지만 설명이나 앞선 알림이 승인이나 근거 제출 의무 면제가 아님을 명시한다 ([role-contracts-trim §0-2](role-contracts-trim.md#0-2-엔진-알림-b)).

기존 §7.4의 64 KiB 출력 잘림을 그대로 적용한다. 키와 미제출 설명은 앞부분에 둔다. 큰 목록은 잘림 표시를 남기며 전부 확인됐다고 쓰지 않는다. 기존 diff·status 조회로 추가 확인하고 재제출할 수 있으며 새 출력 도구나 상한을 만들지 않는다.

다음 submit에서는 같은 Task·attempt의 implement run Events에서 `tool_result`를 읽어 codex.Item의 Name이 submit이고 Output 첫 줄이 같은 키인 경우에만 이미 안내한 것으로 본다. 사용자 summary·notes·일반 tool 출력·model_response 문자열은 증거가 아니다. Runs·Events 읽기나 관련 event 해석 실패는 오류로 돌려주고 조용히 통과시키지 않는다. 별도 캐시·표·파일·승인 토큰은 없다.

이미 안내했다면 현재 adjacent가 여전히 없더라도 기존 리뷰로 진행할 수 있다. 이는 리뷰 이전의 보완 기회를 한 번 제공한다는 뜻이지, 근거 제출 의무를 면제하거나 범위 밖 변경을 승인한다는 뜻이 아니다. CheckSubmit의 전역 규칙은 매번 앞에서 검사한다.

## 4. 저장·중단·리뷰 경계

- **안내 전 또는 tool_result 저장 전 중단:** 인정할 안내 기록이 없으므로 다음 제출에 다시 알린다. tool_call이나 model_response만으로 안내한 것으로 보지 않는다.
- **tool_result 저장 뒤 중단:** 기존 대화 조립으로 안내를 이어받고, 같은 키는 다시 막지 않는다. 새 Engine 인스턴스에서도 DB event로 판정해야 한다. compaction으로 대화에서 과거 출력이 줄어도 원래 event를 읽으므로 반복 억제는 유지된다.
- **안내 저장 실패:** agent의 finishCall 오류를 유지하고 제출 성공·capture로 진행하지 않는다. 메모리 표식만으로 다음 실행에서 통과시키지 않는다.
- **유효한 재제출 뒤 중단:** 기존 run.Result의 Submit.Adjacent와 restart_runs의 복원을 그대로 사용한다. 새 저장소 필드나 restart production 변경은 필요하지 않다.
- **리뷰:** 실제 base..candidate diff와 제출된 adjacent·summary를 기존 경로로 전달한다. 누락을 그대로 남겨 재제출한 경우 reviewer에게 근거 없음이 계속 보여야 하며, reviewer의 changes_requested를 엔진이 무시하지 않는다.
- **오류:** 잘못된 submit은 스냅샷 전에 거부한다. Git·DB 오류는 제출을 받지 않는다. 기존 예산 파일 금지, 취소, 무진전 정책을 우회하지 않는다. 새로운 retry·fallback은 없다.

검증은 단순 안내 문자열 검사에 그치지 않는다. 저장된 tool_result 및 Submit 결과, 새 Engine에서의 반복 억제, 리뷰 진입 횟수, 실제 병합 candidate의 파일 포함·부재까지 확인한다.

## 5. 정본 문서와 운영 관찰

- DESIGN §3.5 (`docs/core/design/03-budgets.md`): 승인 기준은 유지하고 제출 전 누락 안내와 한 번의 보완 기회를 이 설계 §§3–4로 연결한다.
- DESIGN §7.2·§7.3 (`docs/core/design/07-agent.md`): submit은 근거 누락 안내 때 비종료일 수 있으며 같은 응답의 뒤 호출은 버린다는 경계와 adjacent 계약을 연결한다.
- DESIGN §9 (`docs/core/design/09-git.md`): 실제 index를 건드리지 않는 제출 tree 점검을 이 설계 §2로 연결한다.
- `roles/implementer/agent.md`: 안내를 새 finding으로 취급하지 말고 필요한 변경의 근거 보완·자신의 우발적 변경 되돌림·명시적 spec 예외의 summary 기록 뒤 재제출하라고 설명한다. 설명을 지워 문제를 감추거나 자동 승인으로 해석하지 않는다.
- 기존 §17.28-7의 쓰기 직후 규칙, reviewer packet, store schema는 바꾸지 않는다.

운영 관찰은 기존 runs/events와 리뷰 기록을 사용한다. 지표 화면이나 자동 인과 판정기를 만들지 않는다. 테스트 실행·운영 효과 측정은 이 설계 상담에서 수행하지 않았다.

## 6. 하지 않는 것

- 변경 범위 자동 확대, spec 산문의 기계적 승인, 근거 문장의 자동 작성·내용 평가.
- 별도 감독 AI·reviewer 역할·사용자 확인 화면·도구·설정·DB 표 추가.
- adjacent 최대 50개 등 기존 상한 변경, 경로 정규화 정책 변경, reviewer의 규칙 밖 판정 변경.
- 기존 쓰기 직후 규칙 제거, 전체 submit 형식 개편, 무진전·예산·중단 정책 변경.
- 타인이 동시에 Task worktree를 편집하는 상황의 동기화, 정지 뒤 남은 임시 자료 전체 청소 체계 확장.
- 카드의 과거 4·3·5회 리뷰를 모두 누락 탓으로 해석하거나 개선 효과를 수치로 미리 보장하는 일. 부족한 것 1-6의 과거 운영 원문 확인은 운영 관찰로 남긴다.

## 7. Task

모든 크기는 production·테스트·문서 변경을 합친 설계 추정이며 측정치가 아니다. 테스트는 운영 DB·실제 provider·네트워크 없이 수행한다. 엔진 단위 테스트는 가짜 Git을 쓰고 Git 결과는 실제 임시 저장소 및 계약 테스트로 검증한다. 예산 파일은 전역 규칙이므로 변경 허용 경로에 넣지 않는다.

1. **`submit-tree` — 제출할 변경을 임시 tree로 확인한다** (약 290줄) — 이 설계 §§2·4의 Git 오류 경계. 부족한 것: 1-2. 완료 조건 테스트: `TestSubmitTreeMatchesCapture`(추적·미추적·삭제·이름 변경·stage된 무시 파일·stage 후 재수정·공백/줄바꿈 파일명을 표로 검사하여 snapshot 파일 목록이 capture 뒤 ChangedFiles와 같고 동일 내용의 tree가 안정적임), `TestSubmitTreeLeavesIndexUntouched`(성공·오류·취소 뒤 실제 index 바이트·HEAD·작업 파일이 그대로이고 임시 index가 제거됨), `TestSubmitTreeRejectsInvalidInput`(잘못된 base·소유하지 않은 worktree를 거부), `TestSubmitTreeSeparateWorktrees`(서로 다른 worktree의 겹치는 파일명을 동시에 점검해 결과와 index가 섞이지 않음). 변경 허용 경로: `core/gitops/submit_tree.go`, `core/gitops/submit_tree_test.go`, `docs/core/design/09-git.md`. touches: `core/gitops/submit_tree.go`, `docs/core/design/09-git.md`. deps: 없음.

   brief — 왜: 제출 전에는 candidate commit이 없어 기존 리뷰 파일 목록을 바로 쓸 수 없다. 무엇을: 실제 index를 바꾸지 않고 capture와 같은 변경 tree·파일 목록을 얻는다. 어떻게: 기존 소유권 검증·Git 실행기·임시 index 패턴과 ChangedFiles를 사용한다.

2. **`submit-pause` — 누락 안내 뒤 구현 응답을 다시 받는다** (약 230줄) — 이 설계 §§3.1·4·5의 agent 부분. 부족한 것: 1-1, 1-3. 완료 조건 테스트: `TestSubmitAdjacentNoticeContinues`(callback 안내 뒤 Submit 결과 없이 다음 provider 요청에 파일명 전달, 그 응답의 재제출만 성공), `TestSubmitAdjacentNoticeDropsTrailingCalls`(한 응답에 submit 두 개와 쓰기가 있어도 첫 안내 뒤 나머지는 실행·전송하지 않음), `TestSubmitAdjacentCheckOrder`(잘못된 adjacent·dispositions 및 CheckSubmit 오류는 callback 이전 거부, nil callback·빈 결과는 기존 성공, callback 오류는 미제출), `TestSubmitAdjacentNoticeSinkError`(안내 tool_result 저장 오류면 성공 제출하지 않음). 변경 허용 경로: `core/agent/types.go`, `core/agent/finish.go`, `core/agent/loop.go`, `core/agent/submit_scope_test.go`, `docs/core/design/07-agent.md`. touches: `core/agent/types.go`, `core/agent/finish.go`, `core/agent/loop.go`, `docs/core/design/07-agent.md`. deps: 없음.

   brief — 왜: 안내를 보여주기 전에 같은 응답의 두 번째 submit이 통과하면 보완 기회가 사라진다. 무엇을: 검증된 submit에 비종료 점검 경계를 만들고 안내 뒤 다음 모델 응답을 받는다. 어떻게: 기존 CheckSubmit은 유지하고 CheckAdjacent 및 dropCalls·finishCall을 사용한다.

3. **`submit-check` — 실제 변경과 저장된 안내를 대조한다** (약 300줄) — 이 설계 §§2.1·3.2–3.3·4·5의 engine 부분. 부족한 것: 1-1, 1-2, 1-3, 1-4. 완료 조건 테스트: `TestSubmitScopeMissingFiles`(allowed·정확히 대응한 adjacent는 제외하고 누락 파일만 안내, 부적합한 rule 내용은 자동 승인하지 않고 기존 리뷰 대상으로 남김), `TestSubmitScopeUsesStoredNotice`(첫 결과를 DB에 쓴 뒤 같은 키는 통과하고 내용·base·allowed·누락 집합이 바뀌면 다시 안내, 다른 Task·attempt 및 model_response의 흉내 문자열은 효력 없음), `TestSubmitScopeFailures`(Git·Events 오류는 거부, allowed 없음·다른 역할은 점검 미연결, 기존 CheckSubmit 거부 유지). 변경 허용 경로: `core/engine/types.go`, `core/engine/stages.go`, `core/engine/submit_scope.go`, `core/engine/submit_scope_test.go`, `core/engine/fake_git_submit_test.go`, `docs/core/design/03-budgets.md`. touches: `core/engine/types.go`, `core/engine/stages.go`, `core/engine/submit_scope.go`, `docs/core/design/03-budgets.md`. deps: `submit-tree`, `submit-pause`.

   brief — 왜: 제출 형식만으로 실제 누락과 이미 보여준 안내를 구분할 수 없다. 무엇을: 실제 tree·allowed·adjacent를 대조하고 같은 후보의 같은 누락은 한 번만 돌려보낸다. 어떻게: Git interface의 SubmitTree와 CoversPath, 기존 Runs·Events 및 submit tool_result를 사용한다.

4. **`submit-boundaries` — 제출 점검의 중단과 리뷰 연결을 검증한다** (약 290줄) — 이 설계 §§0·3–5. 부족한 것: 1-4, 1-5, 1-6. 완료 조건 테스트: `TestSubmitScopeResetBoundaries`(안내 저장 전 중단은 다시 안내, 저장 후 새 Engine은 반복 차단하지 않으며 압축된 대화와 무관하게 DB event로 판정), `TestSubmitScopeReviewFlow`(안내 후 근거 보완·불필요한 자기 변경 되돌림·spec 예외 재제출을 표로 검사; 저장된 Submit과 reviewer packet 및 병합 candidate의 파일 포함/부재를 단언; 누락 유지 시 근거 없음 표시와 reviewer의 changes_requested 유지), `TestE2ESubmitScope`(실제 임시 Git 경계 하나에서 안내→보완→capture→리뷰의 파일 목록 일치), `TestFakeGitContract`에 SubmitTree 시나리오 추가(가짜와 실제의 안정된 동일성·파일 목록·HEAD 불변·취소 반응 일치; Git 자체의 무시/stage 세부 동작은 submit-tree Task 테스트를 재사용), 기존 `TestE2EReviewPacketKeepsAdjacentAfterRestart`의 capture/gate/review 보존 회귀 유지, `TestRoleContractsLengthAndContent`에 비종료 안내·근거 보완·자기 변경 되돌림·최종 리뷰 판단 계약 검사 추가. 변경 허용 경로: `core/engine/submit_scope_boundary_test.go`, `core/engine/submit_scope_contract_test.go`, `core/engine/fake_git_contract_test.go`, `core/engine/task_allowed_test.go`, `core/agent/packet_test.go`, `roles/implementer/agent.md`. touches: `roles/implementer/agent.md`. deps: `submit-check`.

   brief — 왜: 안내 문자열만 맞아도 재시작·저장·실제 candidate에서 결과가 달라질 수 있다. 무엇을: 보완과 되돌림이 실제 리뷰·저장 상태까지 이어짐을 검증하고 구현자 행동 지침을 맞춘다. 어떻게: 기존 가짜 Git 계약·실제 Git 경계 fixture·재시작 및 reviewer packet 테스트를 확장하고 새 판단 역할은 만들지 않는다.
