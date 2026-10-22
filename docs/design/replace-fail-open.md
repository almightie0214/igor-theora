# 교체 실패에도 엔진을 직전 바이너리로 계속 돌린다 (replace-fail-open)

_revision 9 (2026-10-23): r8 지적 반영. `__execution-contract` 응답에 `rebuild_skip` 필드를 더하면, 착륙 직후에도 돌고 있는 구 부모의 `readExecutionSupport`(`decodeConsole`, 모르는 필드 거부)가 새 바이너리 조회에서 실패한다. 그러면 부모가 launch 전에 exit 1로 멈춘다. 원인은 실행 중인 소비자가 엄격하게 해석하는 응답을 확장 가능한 형식으로 취급한 것이다. 기존 명령과 응답 형식은 바꾸지 않는다. skip 지원은 새 부모만 부르는 별도 조회 `__rebuild-skip`으로 확인한다. 구 바이너리는 이 인자를 모르는 명령으로 보고 `parseArguments` 오류 exit 2(부작용 없음)로 끝나므로 미지원으로 판정된다. 기존 `child` 숫자를 올리는 방법은 쓰지 않는다. 그 숫자는 DB 실행 계약 지원 단계라, 뒤의 계약 2와 뜻이 섞인다._

_revision 8 (2026-10-23): r7 지적 반영. 두 지적은 원인이 같다. (1) skip을 모르는 구 자식이 복귀 자식이 되면 B→H 실패→B가 반복된다. (2) sidecar가 없는데 첫 판정 head가 움직였으면 실패 revision을 모른 채 다시 빌드하고 두 번째 Goal을 만든다. 공통 원인은 부모가 받아들이는 교체 바이너리에 조건이 없어, 반복 방지가 자식의 협조와 runtime 파일 상태에 따라 갈린 것이다. 조건을 부모의 교체 수용에 둔다. 교체 바이너리는 (가) sidecar 첫 줄에 전체 revision이 있고 (나) `__execution-contract` `__rebuild-skip` 조회 성공가 있을 때만 launch한다. 조건을 못 채우면 launch하지 않고, 지금 자식 바이너리로 다시 띄운다(fail open). 그래서 launch된 모든 교체에 실패 head가 있고, 모든 복귀 자식이 skip을 지킨다. r7 판의 "sidecar 없음" 분기와 파일 이름 기반 Goal id는 없앤다._

_revision 7 (2026-10-23): r6 지적 반영. 두 지적(Windows 경로 정규화로 경로 비교가 어긋남, 첫 판정 head가 이미 다른 head J이면 실패 head가 기준이 되지 않음)의 공통 원인은 실패 바이너리의 전체 revision을 경로 일치로 간접 복원한 것이다. 런타임 바이너리 revision의 정본은 이미 빌드가 쓰는 `<binary>.revision` 첫 줄이고, 엔진(`BinaryRevisionOf`)과 UI 교체 판정(§15.6)도 이 파일에 기댄다. 그래서 skip은 그 전체 id를 자식 시작 때 바로 `buildTried`로 둔다. r5에서 이 파일이 없을 때 엔진이 멈추던 것은 파일을 쓴 탓이 아니었다. 부모의 경로별 `failed` 이력이 같은 바이너리 재요청을 exit 1로 막는 fail-closed 경계 탓이었다. 이 경계를 없앤다. 같은 바이너리가 다시 오면 또 하나의 빠른 실패로 복귀하고, 그 사이 재빌드가 sidecar를 다시 써서 다음 복귀부터 skip이 붙어 수렴한다. 경로 비교 함수 추출은 하지 않는다._

_revision 6 (2026-10-23): r5 전에 운영자 점검으로 고쳤다. r5 판은 `.revision`이 없을 때 exit 1을 "한계"로 남겼는데, 이는 좁은 예외였다. 근본 원인은 "무엇이 실패했는지"를 바이너리 옆 파일에서 추측한 것이다. 부모가 실제로 본 것은 실패한 바이너리 경로다. 엔진은 head→경로를 한 규칙(`theora-<head 12자><확장자>`)으로 만든다. 그래서 skip은 실패한 바이너리 경로로 넘긴다. 자식은 빌드하려는 head의 산출 경로가 그 경로와 같으면 그 head(Git이 준 전체 id)를 마지막 시도로 둔다. `.revision` 파일과 축약 id 해석에 기대지 않으므로 한계가 없어진다. 경로 규칙은 `buildCommands` 안의 식을 함수 하나로 빼서 빌드와 비교가 함께 쓴다._

_revision 5 (2026-10-23): r4 지적 반영. (1) 바이너리 파일 이름의 12자 축약 head를 skip에 넣으면 `buildTried` 이후 Git 조상 검사(`commitID`)가 전체 commit id만 받아 재빌드가 막힌다. 원인은 표시용 축약값을 Git 기준 revision으로 쓴 것이다. skip은 `<binary>.revision` 첫 줄의 전체 commit id만 쓴다. 이 값은 엔진 빌드가 바이너리와 함께 반드시 쓴다(§15.4 3단계). 축약값은 Goal id에만 쓴다. (2) 생성 Task의 필수 검사 `go build ./cmd/theora`가 작업 루트에 실행 파일을 남겨 제출 범위를 오염시킨다. 원인은 출력 위치 없는 build를 필수 검사로 둔 것이다. build는 gate에 맡기고 필수 검사는 재현 테스트만 둔다._

_revision 4 (2026-10-23): 사용자 결정으로 알림 방식을 바꿨다(선택지 B). r1~r3은 교체 실패를 Task 하나에 붙인 Maestro 메시지로 처리하려 했다. 붙일 Task를 바꿀 때마다 새 예외가 나왔다. 열린 Task는 다음 stage run이, done Task는 curate run이 메시지를 가렸고, done Task의 사람 넘김은 화면에서 숨었다. 원인은 엔진 차원의 사건을 관련 없는 Task의 run 순서와 넘김 표시에 맡긴 구조다. 이번 판은 부모가 실패 증거를 담은 정해진 형식의 수정 Goal을 직접 등록하고 실행을 시작한다. 그래서 대화를 붙일 Task·Maestro 선택·넘김 표시에 기대지 않는다. r1~r3에서 해결 판정을 받은 부분(계약과 무관한 복귀와 §5 저장 규칙, 복귀 바이너리에만 붙는 skip, launch별 stderr)은 유지한다._

## 0. 결과

사용자 요청(2026-10-23): goal-priority 착륙(`goals.priority` 열 추가) 뒤 자동 재빌드한 새 자식이 시작 직후 실행 계약을 read-only로 읽다가 새 열이 아직 없어 exit 1로 끝났다. 계약 1 부모는 "data retained"로 멈췄고, 엔진이 꺼져 사람이 코드를 직접 고쳤다(원인 수정은 PR #829). 사용자 결정: "앞으로 이런 일이 있어도 엔진은 돌고, theora 내부에서 태스크 만들어서 해결할 수 있도록 fail open으로 수정"한다. 알림 방식은 "엔진이 정해진 형식의 수정 Goal을 직접 등록하고 시작"으로 정했다.

결과:
- 자동 교체 직후 새 자식이 빠르게(10초 안, 0·3 이외 코드) 실패하면 DB 계약과 무관하게 부모가 직전 바이너리 자식을 다시 띄운다. 그 사이 모델 호출·네트워크 호출은 없다. 직전 바이너리도 지금처럼 루프 머리의 DB 계약 지원 검사를 통과해야 하며, 통과하지 못할 때만 자료를 보존한 exit 1이다.
- 복귀 전에 부모가 수정 Goal 하나를 등록하고 실행을 시작한다.
  - id는 `replace-<실패 head 12자>`이고 Task는 `startup-fix` 하나다.
  - Goal·Task spec에 실패 head, 바이너리 경로, 종료 코드, 그 자식의 stderr 마지막 8 KiB가 들어간다.
  - 할 일은 "그 head의 바이너리가 교체 자식으로 시작하지 못한 원인을 고치고 그 실패를 재현하는 테스트를 더한다"이다.
  - 같은 id가 이미 있으면 등록과 시작을 하지 않는다.
  - 이 Goal은 다른 Goal처럼 보드에 보이고, 엔진의 admission·gate·리뷰·병합을 거친다. 착륙하면 재빌드·교체로 새 head가 들어간다.
- 부모는 교체 바이너리를 두 조건을 채울 때만 launch한다. 하나는 sidecar `<binary>.revision` 첫 줄의 전체 revision, 다른 하나는 `__rebuild-skip` 조회 성공다. 못 채우면 launch하지 않는다. WARN을 남기고 요청한 자식의 바이너리로 다시 띄운다. sidecar의 head를 알면 skip도 붙인다. 시작 실패가 아니므로 Goal은 등록하지 않는다.
- 복귀한 자식은 실패한 바이너리를 만든 head로 다시 빌드·교체하지 않는다. 그 head를 마지막 빌드 시도로 두므로, 이후 head는 그 head와의 빌드 대상 diff로 판정한다. skip은 복귀한 바이너리의 launch(그 재시도 포함)에만 붙는다. 다음 교체 자식은 자기 revision으로 시작한다.
- 확인:
  1. `go test ./cmd/theora -run '^TestEngineParent$' -count=1` exit 0. 계약 1 DB에서 가짜 launch가 교체 바이너리로 시작하자마자 exit 1을 내는 사례에서 다음을 확인한다.
     - (가) 다음 launch가 직전 바이너리이고 부모가 exit 1로 끝나지 않는다.
     - (나) 교체 바이너리가 실패 전에 `goals`에 열을 더한 경우도 (가)와 같다.
     - (다) 그 launch 전에 store에 Goal `replace-<head 12자>`와 Task `startup-fix`가 있고, Task가 실행 선택돼 있으며(`TaskExecution.Selected`), spec에 실패 head·종료 코드·그 launch의 stderr만 들어 있다(앞선 launch 출력 없음).
     - (라) 같은 head가 다시 실패해도 Goal이 하나뿐이고 오류 없이 복귀한다.
     - (마) 복귀 launch와 그 재시도의 환경에는 `THEORA_REBUILD_SKIP=<실패 바이너리 .revision 첫 줄의 전체 id>`가 있다(stat 줄 불일치여도 같다). 그 뒤 exit 3으로 다른 바이너리를 띄운 launch에는 없다.
     - (바) 직전 바이너리가 계약 지원 검사에 실패하면 지금처럼 exit 1이다.
     - (아) exit 3으로 요청된 바이너리 옆 `.revision`이 없거나 첫 줄이 전체 id가 아니면, 그 바이너리를 launch하지 않는다. 요청한 자식의 바이너리를 다시 launch하고 WARN을 남기며 Goal은 없다. 이어서 같은 경로가 유효한 sidecar와 함께 다시 요청되면 launch한다.
     - (자) 요청된 바이너리가 `__rebuild-skip`을 지원하지 않으면(exit 2 등) launch하지 않는다. 요청한 자식의 바이너리를 `THEORA_REBUILD_SKIP=<sidecar head>`와 함께 다시 launch하고 WARN을 남기며 Goal은 없다.
     - (차) 새 바이너리의 `__execution-contract` 출력은 변경 전과 바이트가 같다. 변경 전 형식의 디코딩(모르는 필드 거부)으로 읽어도 성공한다. 냉기동은 부모 자신의 바이너리라 조건을 채운다.
     - (사) 등록이 실패하면(예: 계약 0이라 선택 불가, DB 쓰기 오류) WARN 후 (가)와 같이 복귀한다.
  2. `go test ./core/engine -run '^TestRebuild$' -count=1` exit 0. `THEORA_REBUILD_SKIP`이 전체 id H인 엔진은 시작 때 `buildTried`가 H다(실제 Git). 다음 세 경우를 확인한다.
     - 첫 판정 head가 H이거나, H 뒤에 문서만 바뀐 J이면 빌드하지 않는다.
     - H 뒤에 빌드 대상 변경이 있는 head는 빌드한다.
     - H와 갈라진 head는 기존 갈라짐 규칙(`rejectOlderHead`·`BuildChanged`)대로 H 기준으로 판정한다.
     - 값이 없거나, 전체 commit id가 아니거나, `CommitExists`가 거짓이면 WARN 후 지금처럼 자기 revision이 기준이다.
  3. 등록되는 수정 Goal JSON이 `graph.ParseGoalSpec`을 통과한다. 이는 확인 1의 (다)가 등록 경로에서 함께 검사한다.
  4. 전체 검사는 gate가 한다.
  5. 착륙 뒤 운영 확인(운영자): 부모는 교체돼도 옛 바이너리이므로 착륙 뒤 부모를 한 번 재시작한다(DESIGN §15.2). 이후 교체 실패가 생기면 `run.log`에 복귀 WARN이 남고, 엔진이 계속 돌며, 보드에 `replace-…` Goal이 실행 중으로 보인다.

## 1. 부족한 것

1. `cmd/theora/parent.go`의 `checkReplacementFailure` — 계약 1이면 빠른 교체 실패를 "data retained" 오류로 바꿔 부모를 끝낸다. 직전 바이너리 복귀는 계약 0에서만 한다. DESIGN §15.2와 OPERATOR-BRIEF 실행 계약 전환 단락도 "계약 1은 fallback하지 않는다"고 적는다. → Task 1.
2. 복귀의 안전 전제가 문서에 없다. `checkParentChild` → `checkExecutionBinary`는 실행 계약 번호만 비교한다. 새 자식은 `checkedRunDeps`의 `store.Open`에서 schema를 바꾼 뒤에도 실패할 수 있다. 지금 `store.Open`의 변경(`ensureDisplayColumns`의 열 추가, `ensureExecutionSchema`의 계약 열과 status 확장)은 옛 판독기가 무시할 수 있는 추가이거나 실행 계약 번호를 함께 바꾼다. DESIGN §5.2는 "추가 열은 허용"을 읽기 쪽에만 적고, 저장 변경 쪽 규칙은 없다. → Task 1.
3. 교체 실패가 Theora 안의 작업이 되지 않는다. 부모 Maestro 질의(`parentFailures.ask` → `MaestroOnce`)는 10분 안 3회 실패에만 불리고, 동기·최선 노력이다. 반면 Goal 등록(`graph.ParseGoalSpec` → `Store.AddGoal`)과 실행 선택(`Store.SelectExecution`)은 store 경로로 이미 있다. 둘 다 모델 없이 한 번의 DB 쓰기로 끝난다. → Task 1.
4. 실패 head가 어디에도 남지 않는다. 복귀한 자식의 `initRebuild`는 마지막 빌드 시도를 자기 revision으로 두므로 같은 head를 다시 빌드·교체 요청한다. 부모는 경로별 `failed` 이력과 `nextChildBinary`의 "already failed after replacement"로 exit 1이다. 이것은 계약 1 거부와 같은 fail-closed 경계다. → Task 1.
5. 부모는 교체 바이너리를 실행 계약 번호(`checkExecutionBinary`)로만 받아들인다. 그 바이너리의 revision(sidecar)이나 skip 지원은 확인하지 않는다. 그리고 그 조회 응답은 구 부모가 모르는 필드를 거부하므로 확장할 수 없다. 그래서 반복 방지를 부모가 보장할 수 없다. → Task 1.
6. `childStderr`는 launch마다 비우지 않아 앞선 자식 출력이 증거에 섞일 수 있다. → Task 1.

## 2. 설계

**복귀는 계약과 무관하다.** `checkReplacementFailure`의 계약 1 분기를 없앤다. 복귀 대상의 계약 지원은 루프 머리의 `checkParentChild`가 지금처럼 검사한다. 안전 전제는 DESIGN §5.2에 저장 변경 규칙으로 둔다. `store.Open`의 schema 변경은 옛 판독기가 무시할 수 있는 추가(표·열·인덱스)만 한다. 옛 바이너리가 의미를 잘못 다룰 변경(새 status 값, 열 의미 변경, 삭제)은 실행 계약 번호를 함께 올린다. 그래서 계약 검사를 통과한 직전 바이너리는 새 자식이 연 DB에서도 돈다. 부모 자신의 store 쓰기(아래 등록)도 같은 규칙에 기댄다.

**수정 Goal 등록.** 복귀를 정하면 부모는 자식을 띄우기 전에 다음을 한다. 실패해도 부모는 멈추지 않는다.
1. head H는 교체 수용 때 읽은 sidecar 첫 줄의 전체 commit id다(아래 교체 수용). Goal id는 H의 12자, 증거에는 전체 H를 적는다.
2. Goal JSON을 만든다.
   - id `replace-<H 12자>`, 제목 `교체 바이너리 시작 실패를 고친다 (<H 8자>)`.
   - summary는 한 문장, design은 비운다(빈 design은 엔진이 곧바로 발행 완료로 본다).
   - Goal spec에 증거(H·바이너리·종료 코드·stderr 마지막 8 KiB)와 "전체 검사는 gate가 한다"를 둔다.
   - Task `startup-fix`의 spec은 증거와 할 일, 리뷰 전 필수 검사(구현자가 더한 재현 테스트의 `go test` 명령. build·vet·전체 검사는 gate가 하며 작업 루트에 실행 파일을 만들지 않는다), 읽을 DESIGN 절(§15.1·§15.2·§15.4·§5.2)이다.
   - touches·allowed는 `core`·`cmd/theora`·`docs/core`·`roles`다. 원인 위치를 모르므로 빌드 경로 전체이며, 같은 경로 Task와는 admission이 순서를 맞춘다. brief는 why·what·how 각 한 문장이다.
3. `graph.ParseGoalSpec`으로 검증한다. store를 열어 같은 id가 있으면 넘어간다. 없으면 `Store.AddGoal`을 한다. 이어 `ExecutionControl`의 generation으로 `SelectExecution{goal, start, id}`를 한다. issue 사본은 만들지 않는다. 로컬 Goal 카드가 정본이고, 네트워크 호출을 복귀 경로에 두지 않기 위해서다.
4. 어느 단계든 실패하면 WARN(단계와 오류)을 남기고 복귀한다. DB를 쓸 수 없으면 복귀 자식도 같은 오류로 실패해 기존 재시도·Maestro 경로가 받는다.

부모의 `parentFailures`·`ask`(3회 실패 경로)와 Maestro는 바꾸지 않는다.

**실패 head는 복귀 바이너리에만.** 부모는 H(있을 때)와 복귀한 바이너리 경로를 `skip`으로 든다. launch할 바이너리가 복귀 경로일 때만 자식 환경에 `THEORA_REBUILD_SKIP=<H>`를 더한다. 그래서 그 자식의 재시도에는 붙고, exit 3으로 띄운 다음 교체 자식에는 붙지 않는다. 자식 `initRebuild`는 값이 전체 commit id이고 `CommitExists`가 참이면 첫 판정 전에 `buildTried`를 H로 둔다. 그래서 첫 판정 head가 이미 H 뒤로 움직였어도 H 기준 diff로 판정한다. 아니면 WARN 후 지금처럼 자기 revision이다.

**교체 수용.** exit 3 뒤 `nextChildBinary`가 next를 읽으면 부모는 launch 전에 다음을 확인한다.
- 그 바이너리 옆 `<binary>.revision` 첫 줄이 전체 commit id(40·64자 16진)인가. stat 줄은 비교하지 않는다. 필요한 것은 그 빌드의 head이지, 실행 파일이 그 판본인지의 신뢰가 아니기 때문이다.
- 그 바이너리의 `__rebuild-skip` 조회가 exit 0이고 출력이 `1`인가. 이번 변경부터 모든 바이너리는 이 조회에 `1`을 낸다. 시간 상한은 `readExecutionSupport`와 같은 5초다. 기존 `__execution-contract` 명령·응답(`executionSupport`)은 바꾸지 않으므로, 구 부모도 새 바이너리를 지금처럼 읽는다.

둘 중 하나라도 아니면 launch하지 않는다. 요청한 자식의 바이너리를 다시 launch한다(H를 알면 skip 포함). 이 바이너리는 이미 이 조건을 통과해 돌던 바이너리다. 엔진 빌드는 바이너리와 sidecar를 함께 쓰고(§15.4 3단계), 다시 빌드하면 sidecar도 다시 쓰므로 정상 경로에서 거부는 생기지 않는다. 거부는 runtime 파일이 바뀐 경우와, skip 이전 코드로 만든 head로의 교체(갈라진 head)에만 생긴다. 두 경우 모두 엔진은 그대로 돈다.

**실패 이력 경계 제거.** `superviseChildren`의 경로별 `failed` 이력과 `nextChildBinary`의 "already failed after replacement" exit 1을 없앤다. 그 경계는 같은 실패 바이너리로 무한 교체하는 것을 부모 종료로 막았는데, 이제 그 역할은 교체 수용과 skip이 한다. launch된 교체에는 항상 H가 있다. 복귀 자식은 항상 `THEORA_REBUILD_SKIP`을 지키는 바이너리다(냉기동 바이너리이거나 수용 조건을 통과한 바이너리). 그래서 같은 head를 다시 요청하지 않는다. 수정 Goal 등록은 id로 한 번이다. run.state와 DESIGN §15.6은 바꾸지 않는다. 부모가 재시작되면 skip을 잊는다. 그때는 같은 head가 한 번 더 실패해도 Goal이 이미 있어 등록하지 않고 다시 복귀한다.

**stderr는 launch별.** `superviseChildren`이 launch 전에 `childStderr.data`를 비운다. 3회 실패 경로의 증거도 마지막 자식 출력만 담는다.

**계약 0과의 차이.** 계약 0의 복귀는 이미 있다. 이번 변경으로 계약 0에도 skip·stderr 초기화가 적용된다. 계약 0 DB는 실행 선택을 받지 않으므로 Goal 등록 단계에서 WARN으로 끝난다(확인 1의 사).

**계약 0 문구.** §15.2의 "그 실패 경로를 다시 next로 요청하면 exit 1로 무한 교체를 막는다"는 skip 규칙으로 바꾼다.

**하지 않는 것.** 10초 뒤의 실패(일반 재시도 경로) 변경. 부모 자체 교체. 교체 전 DB 사본 기동 검사. Maestro·역할 계약 변경. run.state 형식 변경. issue 사본 생성.

## 3. Task

**`replace-fallback` — 교체 실패에 직전 바이너리로 돌아가고 수정 Goal을 등록한다** — §0 결과·확인 1~3, §1의 1~6, §2.

- `checkReplacementFailure`의 계약 1 거부를 없앤다.
- 복귀 전 §2의 수정 Goal을 만들어 검증·등록·시작한다. 같은 id면 넘어가고, 실패는 WARN이다.
- 교체 수용: sidecar 전체 revision이 없거나 `__rebuild-skip` 조회가 실패하는 교체 바이너리는 launch하지 않고 요청한 자식의 바이너리로 다시 띄운다(WARN, Goal 없음). `__rebuild-skip` 명령(출력 `1`)을 `__execution-contract`처럼 인자 해석 전에 처리한다. 기존 `__execution-contract` 응답은 바꾸지 않는다.
- 실패 head H와 복귀 바이너리를 `skip`으로 들고, 복귀 바이너리 launch에만 환경 `THEORA_REBUILD_SKIP=<H>`로 넘긴다. 경로별 `failed` 이력과 `nextChildBinary`의 실패 이력 exit 1을 없앤다. launch마다 `childStderr`를 비운다.
- 자식 `initRebuild`가 유효한 `THEORA_REBUILD_SKIP`(전체 id, `CommitExists`)을 첫 판정 전 `buildTried`로 둔다.
- `TestEngineParent`에 §0 확인 1의 (가)~(차) 사례, `TestRebuild`에 §0 확인 2 사례를 더한다. `t.Setenv`는 병렬 테스트에서 쓸 수 없으므로 환경 사례는 직렬로 둔다. `TestRebuild` 상위의 `t.Parallel()`도 함께 뺀다.
- 문서: DESIGN §15.2 표 아래 단락의 계약 1 문장을 이 규칙(복귀·수정 Goal·skip)으로 바꾸고, §15.4 재빌드 판정에 `THEORA_REBUILD_SKIP`(시작 때 마지막 빌드 시도를 실패 head로)을 더한다. §15.2의 실패 경로 재요청 exit 1 문장을 skip 규칙으로 바꾼다. §5.2에 저장 변경 규칙을 더하고, OPERATOR-BRIEF 실행 계약 전환 단락의 "자동 fallback하지 않는다"를 고친다. TESTS.md의 EngineParent·Rebuild 설명에 규칙을 더한다. 날짜·관측 수치는 쓰지 않는다.
- touches: `cmd/theora/parent.go`, `cmd/theora/main.go`, `cmd/theora/execution_contract.go`, `core/engine/rebuild.go`, `docs/core/design/15-engine.md`, `docs/core/design/05-storage.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/TESTS.md`.
- 변경 허용 경로: touches와 `cmd/theora/contracts_test.go`, `cmd/theora/execution_contract_contract_test.go`, `core/engine/contracts_test.go`, `core/engine/contract_rebuild_worker_test.go`, `core/policy/tests_test.go`.
- deps: 없음.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestEngineParent$' -count=1`, `go test ./core/engine -run '^TestRebuild$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §5.2 읽기 전용 연결, §15.1 부모·자식과 냉기동, §15.2 감독·종료·재진입, §15.4 재빌드와 교체 시점, §10의 Goal 등록·실행 선택.
- brief:
  - why: 새 바이너리가 시작 직후 실패하면 계약 1 부모가 멈춰 엔진 전체가 꺼지고, 고칠 Task를 만들 엔진도 없어 사람이 직접 고쳐야 한다.
  - what: 빠른 교체 실패에 직전 바이너리로 곧바로 돌아가 엔진을 계속 돌리고, 실패 증거를 담은 수정 Goal을 엔진이 직접 등록·시작하며, 같은 head로 재교체하지 않는다.
  - how: 계약 1 분기와 실패 이력 exit 1 제거, 교체 수용 조건(sidecar 전체 revision·__rebuild-skip 조회), 복귀 전 정해진 형식 Goal을 ParseGoalSpec·AddGoal·SelectExecution, 복귀 바이너리 launch에만 THEORA_REBUILD_SKIP, initRebuild의 buildTried, launch별 stderr.
- 크기 약 60~90줄(production).
