# retro가 같은 본문의 함수 묶음을 카드로 알린다 (retro-dup)

_revision 2 (2026-10-21): r1 지적 반영 — 묶음 줄 수는 구성원 본문 줄 수의 최솟값으로 정함, 테스트 상한 갱신 문구·`tests_test.go` 제거, §10 문단(작업 트리 측정·JSON 포함) 수정 범위 추가._

## 0. 결과

사용자 요청(2026-10-21): "retro가 구조적인 것도 개선으로 잡나? 불필요한 테스트나 중복된 코드 같은 것들 말야." → 확인 결과 불필요한 테스트는 TESTS.md 계약 목록(`TestContractList`)이 gate에서 이미 막고, 중복 코드는 어떤 검사도 없었다. 사용자 결정: "찾아낸 걸 알려주면 그걸 확인해서 정리할지 말지 정하면 되는 거지? 좋아. 그렇게 가져가자." Jev·LLM 판정은 쓰지 않는다. 후보가 적어(아래 관측) 사람이 카드를 읽고 정하는 것으로 충분하고, §12.8의 "지표 계산에는 LLM·Jev를 쓰지 않는다"를 그대로 둔다.

- retro run이 읽는 main head worktree에서 **정규화한 본문이 같은 함수 묶음**을 기계적으로 세어 Metrics에 `dup_groups`(묶음 수)와 `dup_lines`(묶음마다 `묶음 줄 수 × (함수 수 − 1)`의 합, 하나로 합치면 지울 수 있는 줄의 추정치). 묶음 줄 수는 구성원 본문 줄 수의 최솟값이다(공백·주석·줄바꿈으로 줄 수가 달라도 정규화 열이 같으면 한 묶음이고, 정렬·지표는 이 최솟값을 쓴다)를 더한다. packet의 `# Duplicates`에 묶음 목록(줄 수와 `경로:줄 함수이름`)을 준다. retro는 이 두 지표를 evidence로 카드를 쓸 수 있고, 카드 채택·정리 여부는 사용자가 정한다(기존 §19·§20 흐름 그대로).
- 같은 본문의 판정: 함수 본문의 AST에서 식별자 이름과 리터럴 값을 지우고 선택자(필드·메서드) 이름, 문장·식의 종류와 순서만 남긴 열이 같으면 같은 묶음이다. 본문(여는 중괄호 줄부터 닫는 중괄호 줄까지)이 6줄 이상인 함수·메서드만 본다. 대상은 root 아래 `_test.go`가 아닌 `.go` 파일이며 이름이 `.`으로 시작하는 디렉터리와 `vendor`·`testdata`·`node_modules`는 건너뛴다. 파싱 실패는 오류다(측정 실패를 0으로 숨기지 않는다). Go 파일이 없으면 두 값 모두 0이다.
- `theora retro metrics`도 같은 두 지표를 현재 작업 트리(`cfg.Project.Path`)에서 재어 표와 JSON 모두에 더한다. 이 두 값은 `--since` 기간과 무관한 현재 트리 측정이다. 엔진과 명령이 같은 함수를 쓴다.
- 확인:
  1. `go test ./core/policy -run '^TestDuplicateScan$' -count=1` exit 0. 이름·리터럴만 다른 두 함수가 한 묶음이 되는 경우, 본문이 6줄과 8줄로 다른 같은 정규화 함수가 한 묶음이 되고 묶음 줄 수가 6인 경우, 문장 종류나 선택자 이름이 다르면 다른 묶음인 경우, 5줄 본문은 세지 않는 경우, 테스트 파일·`vendor`·`.`디렉터리를 건너뛰는 경우, 묶음이 줄 수 내림차순·함수가 경로 순인 경우, 파싱 실패가 오류인 경우가 표에 있다.
  2. `go test ./core/engine -run '^TestRetroCards$' -count=1` exit 0. 주입된 측정 결과가 Metrics의 `dup_groups`·`dup_lines`와 packet `# Duplicates`에 들어가고 카드 evidence로 통과하는 경우, 측정 함수가 없으면 두 지표가 없는 경우가 표에 있다.
  3. `go test ./cmd/theora -run '^TestRetroControls$' -count=1` exit 0. `retro metrics`가 두 지표를 표·JSON 모두에 보이고 `--since`를 바꿔도 같은 값인 경우가 표에 있다.
  4. 전체 검사는 gate가 한다. 착륙 뒤 첫 retro 카드는 운영자가 읽는다.

### 관측 (2026-10-21, main 0bf3f6f0, 읽기 전용 스캔)

- 프로덕션 함수 2,707개. 위 정규화로 본문이 같은 6줄 이상 묶음 10개. 상위 셋은 모두 진짜 중복이었다: `rebuildEdges`/`rebuildRuns`(27줄, 표 이름만 다름), `issueCard`(cmd/theora와 core/engine에 바이트 단위로 같음), `addBriefTask`/`addDesignTask`/`addLanesTask`/`addRetroTask`(15줄 × 4).
- 5-gram 유사도 0.8 이상의 근사 중복은 9쌍 더 있었다. 이 Goal은 정확 일치만 센다. 정확 일치 목록이 비면 그때 근사 일치를 더할지 본다.
- 전체가 19건이라 사람이 몇 분이면 다 읽는다. Jev로 "합칠 가치가 있는가"를 거를 자리가 없다.

## 1. 부족한 것

- 코드 트리를 재는 곳은 `core/policy`의 `MeasureBudget`(줄 수·패키지·테이블)뿐이고 함수 본문 비교가 없다.
- 엔진은 `core/policy`를 import하지 못한다(§2.2). 줄 수는 `Deps.MeasureLines`로 주입받는데(`cmd/theora/line_budget.go`) 중복 측정 주입이 없다.
- `retroPacket`(`core/engine/retro_packet.go`)은 store 지표·Reviews·Lessons·Cards·Goals만 싣고 worktree를 읽지 않는다. `cmd/theora/retro.go`의 `retro metrics`도 store만 읽는다.
- DESIGN §12.8 지표 표·packet 문단, §10의 `retro metrics` 행이 지금 동작만 적는다. TESTS.md에 중복 측정 계약이 없다.

## 2. Task

**`dup-metric` — retro 지표에 같은 본문 함수 묶음을 더한다** — §0 전부.

- `core/policy/duplicates.go`: `Duplicates(root string) ([]Duplicate, error)`. `Duplicate{Lines int; Functions []string}`이고 `Lines`는 구성원 본문 줄 수의 최솟값, `Functions`는 root 기준 슬래시 경로 `경로:줄 이름`(메서드는 `수신자.이름`)으로 경로 순이다. 묶음은 줄 수 내림차순, 같으면 첫 함수 경로 순이다. 정규화·대상·건너뛰기·오류는 §0대로다. `go/parser`·`go/ast`만 쓴다.
- `core/engine/types.go`: `Deps.MeasureDuplicates func(string) ([]Duplicate, error)`와 `engine.Duplicate{Lines int; Functions []string}`(`LineBudget`처럼 engine 쪽 타입). nil이면 두 지표와 `# Duplicates`를 넣지 않는다.
- `core/engine/retro_packet.go`·`retro.go`: `retroPacket`이 worktree 경로를 받아 측정하고 `metrics.Values["dup_groups"]`·`["dup_lines"]`(Runs 없음)를 더한 뒤 packet에 `# Duplicates` 절을 `# Metrics` 다음에 둔다. 첫 줄은 "Functions whose normalized bodies are identical (body ≥ 6 lines); evidence metrics dup_groups, dup_lines."이고, 묶음마다 `<lines> lines: <경로:줄 이름>, ...` 한 줄, 50묶음을 넘으면 `(+n more)` 한 줄이다. 측정 오류는 retro run 실패다. 카드 검증(`ValidateCards`)은 그대로라 두 지표가 evidence로 통과한다.
- `cmd/theora/run.go`: Deps에 `MeasureDuplicates`를 붙인다(변환은 `line_budget.go`의 `measureLines`처럼 cmd 쪽 3줄). `cmd/theora/retro.go`: `retro metrics`가 `cfg.Project.Path`에서 같은 함수로 두 지표를 더해 표·JSON에 보인다.
- DESIGN §12.8: 지표 표에 `중복 코드` 행(계산·대상·두 이름), packet 문단에 `Duplicates`, "지표 계산에는 LLM·Jev를 쓰지 않는다"는 그대로. §10 명령 표의 `retro metrics` 행과 `retro metrics`·`retro attempts` 문단("`--json`은 store 반환값을 그대로 출력한다")을 고쳐, 두 지표는 `--since`와 무관한 현재 작업 트리 측정이며 표·JSON 양쪽에 들어간다고 적는다.
- TESTS.md: `core/policy`에 `DuplicateScan — 저장소의 정규화 본문이 같은 6줄 이상 함수 묶음을 테스트·vendor 밖에서 결정적으로 세고 파싱 실패를 0으로 숨기지 않는다 — DESIGN §12.8`. `RetroCards`·`RetroControls` 문장에 코드 중복 근거를 더한다.
- 변경 허용 경로: `core/policy/duplicates.go`, `core/policy/contracts_test.go`, `core/engine/types.go`, `core/engine/retro.go`, `core/engine/retro_packet.go`, `core/engine/contracts_test.go`, `cmd/theora/run.go`, `cmd/theora/line_budget.go`, `cmd/theora/retro.go`, `cmd/theora/contracts_test.go`, `docs/core/design/12-roles.md`, `docs/core/design/10-cli.md`, `docs/core/TESTS.md`.
- 리뷰 전 필수 검사: `go test ./core/policy -run '^TestDuplicateScan$' -count=1`, `go test ./core/engine -run '^TestRetroCards$' -count=1`, `go test ./cmd/theora -run '^TestRetroControls$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §12.8 Retro(지표·packet·카드), §2.2 import 방향, §3.3 필요한 테스트, §10 `retro metrics`.

## 3. 착륙 뒤 운영자 확인

- 재빌드 뒤 `.theora/retro/run-now`로 retro를 한 번 돌려 카드에 `dup_groups`·`dup_lines` evidence와 묶음 위치가 나오는지 본다. 정리할지는 사용자가 카드를 읽고 정한다.
