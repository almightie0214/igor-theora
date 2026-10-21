# 여러 패키지 Task에서 delegate를 강하게 권한다 (delegate-nudge)

_revision 2 (2026-10-21): r1 지적 반영 — 강제로 읽히는 "only when"·명령형을 강한 권유로, 도구 안내 줄에 가용·독립 조건을 넣고, lane 4개 상한(많으면 묶음)을 적는다._

## 0. 결과

사용자 요청(2026-10-21): delegate-lanes 착륙 뒤 sol은 조건이 맞는 Task마다 delegate를 썼는데 딥시크는 한 번도 쓰지 않는다. 강제하면 잘 쓰는 다른 모델까지 묶이므로 "프롬프트에서 더 강한 권유를 사용해보는건 어떨까?"

- implementer 계약이 따로 바꿀 수 있는 여러 패키지 Task에서 delegate를 **강하게 권한다**. 코드를 쓰기 전에 나눌지 정하고, 혼자 하면 submit notes에 이유를 쓴다. 엔진·도구·검사는 바뀌지 않으며 강제하지 않는다.
- 도구 안내(`roles/implementer/tools.md`) 첫머리의 짧은 지시문에 delegate 줄이 더해진다. 같은 위치의 edits 지시문은 딥시크가 채택했다.
- 확인:
  1. `go test ./core/agent -run '^TestRoleFiles$' -count=1` exit 0.
  2. 전체 검사는 gate가 한다.
  3. 착륙 뒤 운영 관찰(운영자 담당, 미실행): 착륙 뒤 딥시크가 맡은 implementer run 중 allowed가 독립 패키지 둘 이상에 걸친 run에서 delegate 호출 수를 센다.

### 관측 (2026-10-21, main 1b001c3b)

- delegate-lanes 착륙 뒤 delegate 호출은 gpt-6.1-sol run 8319·8328·8329·8348에서 각 1회였다(lane run 5개 모두 succeeded). 딥시크 implementer run 13개(8368~8436)는 0회다. 그중 8434(allowed: `cmd/theora`·`core/config`·`core/engine`)와 8436(`core/agent`·`cmd/theora`)은 계약의 조건에 맞는다.
- delegate는 provider와 무관하게 모든 implementer run에 연결된다(`core/engine/stages.go`의 `bindLanes`). 지금 계약 문구는 `roles/implementer/agent.md`의 "Never delete tests" 다음 단락 하나로, "When delegate is available and …"의 조건문이다. 도구 안내 첫머리에는 edits 지시문만 있다.

## 1. 부족한 것

- 권유가 긴 계약 중간의 조건문 하나라서 모델이 선택 사항으로 읽는다. 언제 정하는지(코드 쓰기 전), 안 쓰면 무엇을 하는지(이유 기록)가 없다.
- DESIGN §12(`docs/core/design/12-roles.md` 37행)가 같은 조건문을 적는다.

## 2. Task

**`nudge` — delegate를 여러 패키지 Task의 기본으로 권한다** — §0 전부.

- `roles/implementer/agent.md`: "When delegate is available and …" 단락을 아래 글로 바꾼다(문장은 이대로 쓴다).

  > Decide how to split the work before you write any code. When delegate is available and the Task's allowed paths span two or more packages that can be changed independently once the interface is fixed, strongly prefer delegating: agree on interfaces first (signatures and file names), assign the other packages' work to up to four lanes with nonoverlapping paths (group packages when there are more), and implement your own share while the lanes run. Implementing several packages one after another yourself is slower and fills your context. If you choose to work alone on such a Task, state the reason in submit notes. Each brief must say what to change and which test commands to run. While lanes work, do not write their paths; if you have no work left, call submit to join. After the join notice, inspect every lane's result and run `go build ./...` and the changed packages' tests yourself before submitting again.

- `roles/implementer/tools.md` 첫 줄 앞에 한 줄을 더한다: `When delegate is available and the allowed paths span two or more independently changeable packages, prefer to call delegate before your first edit.`
- DESIGN §12(`docs/core/design/12-roles.md` 37행)를 같은 규칙으로 고친다: delegate가 있고 allowed가 인터페이스를 정하면 따로 바꿀 수 있는 패키지 둘 이상에 걸치면 코드를 쓰기 전에 나눌지 정하고 delegate(최대 4 lane, 많으면 묶음)를 강하게 권하며, 혼자 하면 그 이유를 submit notes에 적는다. 강제가 아닌 권유인 이유(잘 쓰는 모델을 묶지 않는다)를 한 문장 적는다.
- 변경 허용 경로: `roles/implementer/agent.md`, `roles/implementer/tools.md`, `docs/core/design/12-roles.md`.
- 테스트를 더하지 않는다. 계약 문구는 모델 권유이며 새 외부 약속이 아니다(DESIGN §3.3). `TestRoleFiles`의 기존 길이·중복 검사를 지킨다.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestRoleFiles$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §12의 implementer 단락, §3.3.
