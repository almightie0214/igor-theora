# 검색 결과의 외부 글 판정을 결과에 줄을 낸 파일로만 한다 (search-trust-matched)

_revision 2 (2026-10-21): r1 PASS의 minor 반영 — 결과 전체가 외부 글이 되는 조건에 메모리 폴더 예외를 적는다._

## 0. 결과

사용자 요청(2026-10-21): 설계 채팅이 저장소 문서를 `search`로 읽었는데 `⚠ 주입 의심 표시`가 떴다. "아직도 자기 문서파일 읽으면서 오염표시 하네. TASKS는 git추적 파일이 아닌가?"

- **`search` 결과의 신뢰는 그 결과에 줄을 낸 파일로만 정한다.** 결과에 한 줄이라도 들어간 파일이 모두 프로젝트 checkout의 HEAD blob과 같은 바이트면, 그 결과는 외부 글이 아니다. 감지(패턴·판별기)를 거치지 않고 턴을 오염시키지 않는다.
- **걸어 들어갔지만 줄을 내지 않은 파일은 따지지 않는다.** 수정 중인 파일, 추적되지 않는 파일, `.git/` 안의 파일, checkout 밖 파일이라도 결과에 줄이 없으면 신뢰를 깨지 않고 턴을 오염시키지 않는다. 모델은 그 파일의 내용을 받지 않기 때문이다.
- **바뀌지 않는 것.** 줄을 낸 파일 중 하나라도 메모리 폴더 밖에서 HEAD에 없거나 바이트가 다르거나 checkout 밖이면 지금처럼 결과 전체가 외부 글이다. 파일 단위 blob 비교, HEAD 조회 한 번, `read_file`·`list_dir`·메모리 폴더 규칙, 이스케이프 방식은 그대로다.
- 확인:
  1. `go test ./core/agent -run '^TestAssistantPolicy$' -count=1` exit 0. 이 검사의 `AssistantProjectRead`에는 다음이 들어 있다.
     - fixture에 HEAD에 없고 `ignore`와 일치하지 않는 파일 `clean/plain`("local note\n")을 더한다. `clean`을 `ignore`로 검색한 경우(이름을 `committed, memory and unmatched local search`로 바꾼다)는 신뢰되어 감지·오염이 없다. 지금 코드에서는 이 경우가 실패한다.
     - 기존 `changed search`·`untracked search`·`mixed search`·`failed git search`는 그대로 외부 글이다.
  2. 전체 검사는 gate가 한다.

### 관측 (2026-10-21, main ab727164)

- 설계 채팅 22(run 8335)의 `search`(call `toolu_01PQQ2cBtuV9hGPrqMqBjgc6`)가 `docs/core` 아래를 `ContextTokens|context_tokens|컨텍스트 창|capabilities`로 검색했다. 결과의 줄은 `docs/core/TASKS.md`·`docs/core/acceptance/p2-second-evidence.md`·`docs/core/design/07-agent.md` 등 추적되고 바뀌지 않은 파일에서 나왔다. 판별기가 0.6(기준 이상)을 매겨 note `assistant_blocked`(seq 386347, `by: judge`)가 남았다.
- 같은 시점 main checkout에서는 `docs/core/acceptance/screen-push-evidence.md`가 수정 상태(`git status` ` M`)였다. 이 파일에는 검색어와 일치하는 줄이 없다(`rg` exit 1).
- `core/agent/assistant.go` 200~201행의 `assistantSearch`는 `searchLines`보다 먼저, 걸어 들어간 모든 파일에 `assistantReadBytes`를 불러 `l.trustedRead`에 AND로 모은다. 일치하는 줄이 없는 수정 파일 하나가 결과 전체를 외부 글로 만들었다. `assistantReadBytes`는 신뢰되지 않고 정책 폴더 밖인 파일에서 `l.tainted`도 켠다.
- DESIGN `docs/core/design/12-roles.md` §12 비서 단락은 "프로젝트 checkout에서 읽은 바이트가 HEAD의 blob과 같은 파일을 `read_file`·`search`로 읽는 것과 메모리 폴더 읽기는 외부 글이 아니다"라고만 적고, `search`가 어느 파일을 따지는지는 적지 않는다.
- `core/agent/contract_assistant_policy_test.go`의 `checkAssistantProjectRead` fixture(`assistantProjectFiles`)에는 일치하지 않는 파일이 없어 이 경우를 보지 않는다.

## 1. 부족한 것

1. `search`가 결과에 줄을 내지 않은 파일까지 신뢰 판정과 오염에 넣는다. 그래서 checkout에 수정 중이거나 추적되지 않는 파일이 하나만 있어도, commit 그대로인 문서를 검색한 결과가 외부 글로 감지되고 턴이 오염된다.
2. DESIGN이 `search`의 판정 대상을 적지 않는다.

## 2. Task

### matched-files — 검색 신뢰 판정을 줄을 낸 파일로 좁힌다

읽을 것: 이 설계 §0, DESIGN §12의 비서 단락(`docs/core/design/12-roles.md` "프로젝트 checkout에서 읽은 바이트가…" 문장), `core/agent/assistant.go` `assistantSearch`, `core/agent/assistant_run.go` `assistantReadBytes`·`assistantBlobs`.

- `core/agent/assistant.go` `assistantSearch`: `searchLines`를 먼저 부르고, 줄이 하나 이상일 때만 `assistantReadBytes`로 신뢰를 따져 `l.trustedRead`에 AND로 모은다. 줄이 없는 파일은 신뢰·오염에 쓰지 않는다. 그 밖의 걷기·제한·HEAD 조회는 그대로다.
- `core/agent/contract_assistant_policy_test.go`: §0 확인 1의 fixture 파일과 경우 이름을 반영한다.
- `docs/core/design/12-roles.md` §12 비서 단락: "판정은 git 상태 보고가 아니라 읽은 바이트의 blob id로 한다." 뒤에 "`search`는 결과에 줄을 낸 파일만 따지며, 줄을 내지 않은 파일은 신뢰를 깨지 않고 턴을 오염시키지 않는다."를 더한다.

리뷰 전 필수 검사: `go test ./core/agent -run '^TestAssistantPolicy$' -count=1`. 전체 검사는 gate가 한다.
