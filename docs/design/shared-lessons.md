# 교훈을 프로젝트 사이에 나눈다 (shared-lessons)

모든 프로젝트의 교훈 쌍을 홈 `~/.theora/lessons/`에 모아 curator가 프로젝트와 무관한 공용 digest로 접고, 모든 프로젝트의 implementer·독립 리뷰가 자기 프로젝트 교훈에 더해 그 공용 교훈을 받는다.

## 0. 결과

**요청.** "교훈이라는 건 프로젝트를 막론하고 사용할 수 있지 않을까" — 지금 교훈은 프로젝트마다 갇혀 있어, 교훈이 하나도 없는 board-game은 Theora에서 쌓인 실패 유형을 받지 못한다.

**사람의 결정.**
- 두 층으로 나눈다. 홈의 공용 digest와 지금의 프로젝트 digest를 함께 둔다.
- implementer 교훈과 reviewer 교훈을 모두 공유한다. 두 자료는 지금처럼 섞지 않는다.
- 공용 digest는 모든 프로젝트의 원자료 쌍을 입력으로 만든다. 프로젝트 digest를 다시 요약하는 방식은 고르지 않았다.
- 같은 유형이 공용과 프로젝트 양쪽에 있으면 프로젝트 것만 넣는다. 각 프로젝트는 자기 교훈에 더해, 다른 프로젝트에서만 나온 유형을 받는다.
- 이 "같은 유형"은 쌍의 출처로 정한다. 자기 프로젝트 쌍이 하나라도 든 공용 유형은 받지 않는다. 두 digest가 따로 갱신되어 생기는 짧은 중복·숨김은 받아들인다. 설계 리뷰 r2 뒤, 둘 다 넣기와 curator 표시 방식 대신 이것을 골랐다.

**결과(관찰 가능한 상태).**
1. 홈 `~/.theora/lessons/`(implementer)와 `~/.theora/lessons/reviewer/`에 공용 `log`·`pairs.md`가 있다. 등록된 모든 프로젝트의 쌍이 `<프로젝트 key>/<원래 id>`로 한 번씩 들어 있다. 이미 쌓인 쌍은 착륙 뒤 첫 엔진 시작에서 채워진다. 여러 프로젝트 엔진이 동시에 시작해도 어느 프로젝트의 쌍도 빠지지 않는다.
2. curator가 공용 쌍을 log 순으로 접어 같은 디렉터리에 공용 `digest.md`를 게시한다. 유형 문장에는 프로젝트 이름·경로·제품 고유 구성요소가 없다. 쌍을 낸 프로젝트의 엔진이면 어느 엔진이든 남은 batch를 이어서 접는다. 그래서 프로젝트 하나가 빠지거나 다른 엔진이 접는 중이어도 공용 log 처리가 멈추지 않는다.
3. 모든 프로젝트의 implementer(prepare)와 독립 Task·Goal 리뷰는 자기 역할의 프로젝트 유형과 공용 유형을 함께 후보로 받는다. 선택 규칙(Jev p≥0.7, 판정 불가면 count 순 12,000 rune)은 지금과 같다.
   - 공용 유형이 그 프로젝트의 쌍을 하나라도 담고 있으면 그 프로젝트에는 넣지 않는다. 유형 이름이 서로 달라도 같다. 그래서 각 프로젝트는 다른 프로젝트 쌍으로만 이루어진 공용 유형을 받는다.
   - 두 digest는 따로 갱신된다. 공용 curate가 그 프로젝트의 새 쌍을 아직 접지 않았으면 같은 양상이 프로젝트 유형과 공용 유형으로 두 번 들어갈 수 있다.
   - 반대로 프로젝트 curate가 자기 새 쌍을 아직 접지 않았으면, 그 쌍이 든 공용 유형의 양상이 어느 쪽에도 없을 수 있다.
   - 두 경우 모두 해당 curate가 다음 batch를 접을 때까지이며, 각 curate의 시작 기준인 새 쌍 20개 미만 동안이다.
4. 같은 파일 교훈(`# Lessons from the same files`)은 지금처럼 자기 프로젝트 쌍에서만 고른다.
5. 교훈 폴더가 없는 프로젝트(board-game)도 공용 digest가 게시된 뒤 시작하는 attempt부터 공용 교훈을 받는다. prepare·review note의 `lessons_given`에 `shared_digest`(공용 through)와 `shared_types`(고른 공용 유형 id)가 남는다.

**확인 방법.**
- 리뷰 전 필수(구현자, attempt worktree): §9 각 Task의 완료 조건 테스트. 실행은 기존 gate가 맡는다. `theora.gate.json`의 gatetest가 `core/engine`·`cmd/theora` 변경을 포함해 테스트를 돌리고, 후보에 묶인 결과가 `Gate results:`로 리뷰어에게 간다. 별도 Task `checks`는 두지 않는다.
- 착륙 뒤 관찰(운영자인 사람, 운영 엔진, 착륙 뒤 첫 재시작부터 공용 curate가 따라잡을 때까지, 근거는 아래 파일과 run note):
  - (a) `~/.theora/lessons/log` 줄 수가 그 시점 Theora `.theora/lessons/log` 줄 수와 같다.
  - (b) shared-implementer curate run이 160쌍 batch로 이어서 succeeded로 끝나고, 공용 `digest.md` 첫 줄의 through가 공용 log 줄 수에 닿는다.
  - (c) 운영자가 공용 digest를 읽어 Theora 고유 낱말(파일 경로, SSE, 승인 카드, 콘솔 화면 이름 등)이 유형 문장에 없음을 확인한다.
  - (d) board-game의 다음 Task prepare note에 `shared_types`가 비어 있지 않다.
  - reviewer 공용 쌍은 관찰 시점에 1개뿐이라(§1-6) reviewer 공용 digest는 20쌍이 쌓인 뒤 생긴다. 이 관찰은 Goal 완료 조건이 아니다.

## 1. 빈 곳

1. 교훈 디렉터리는 프로젝트 안 하나뿐이다. `core/engine/lessons.go:44-46`의 `lessonsDir`는 `<ProjectPath>/.theora/lessons`를 돌려주고, 선택은 그 디렉터리(reviewer는 `reviewer/`)의 digest 하나만 읽는다(`lessons.go:90-98`). DESIGN도 그렇게 적는다(`docs/core/design/02-dependencies.md:27`, `docs/core/design/05-storage.md:288`, `docs/core/design/12-roles.md:163`, `:167`).
2. 관찰: `I:\project\board-game\.theora` 아래에 `lessons/`가 없다(assistant·backups·config·data·outputs·salvage·tmp·worktrees만 있음). 그래서 board-game의 implementer·reviewer는 교훈을 하나도 받지 못한다.
3. 쌍 기록은 프로젝트 파일에만 쓴다. implementer는 `lessons_pairs.go:123-129`, reviewer R·D는 `:167-183`, D는 `:258-277`이다. 홈에 사본을 두는 자리가 없다.
4. 엔진은 홈 경로를 모른다. `Deps`(`core/engine/types.go:190-239`)에는 host가 넣는 `ProjectKey`가 있을 뿐이다. 이 key는 정규화한 경로의 sha256이다(`cmd/theora/engine_host.go:294`). host는 홈 `~/.theora`를 알고 있다(`engine_host.go:80`, `:99`).
   - 한 host 프로세스가 등록된 모든 프로젝트 엔진을 각자 goroutine으로 동시에 시작한다(`engine_host.go:233-246`, `docs/core/design/01-scope.md:9`).
   - 쌍 쓰기는 엔진마다 다른 `mergeMu`로만 직렬화된다(`merge.go:48`, `lessons_pairs.go:204`). 그래서 같은 홈 파일에는 엔진 밖의 잠금이 필요하다.
   - 기다리는 잠금 `LockFile`과 기다리지 않는 `TryLockFile`이 이미 있다(`core/codex/auth.go:209-238`. 프로세스가 죽으면 OS 잠금도 풀린다).
   - 경합 때 건너뛰는 잠금은 동시 시작에서 한 프로젝트의 처음 채움을 빠뜨린다(r1 리뷰 지적 1).
5. curate 자료는 implementer·reviewer 둘뿐이다(`core/engine/curator.go:86-113`).
   - 교대는 둘 중 "전역 마지막 run의 다른 쪽"이다(`:109-112`).
   - 자료별 최근 run과 실패 차단 기록은 그 엔진의 프로젝트 DB에서만 읽는다(`:121-158`).
   - batch는 through 뒤 log 전부를 담는다(`:212-219`).
   - 대상 Task는 마지막 쌍의 task 줄로 자기 Store에서 찾는다(`:220-228`).
   - 알림을 받으면 먼저 소비하고, 대상이 없으면 버린다(`:37-41`, `:63-65`). 성공 뒤 재알림은 자기 엔진만 깨운다(`core/engine/curator_spec.go:52-54`, `lessons_pairs.go:159-165`).
   - 그래서 "batch에 자기 쌍이 있는 엔진만 연다"는 규칙이면 다른 프로젝트 쌍만 남은 batch에서 처리가 멈춘다(r1 리뷰 지적 2).
   - curate 판정은 `mergeMu`를 잡은 뒤 `unlockMerge`로 놓는데, 이 함수는 놓을 때마다 자기 엔진을 깨운다(`core/engine/wake.go:66-69`). 그래서 `mergeMu`를 잡은 뒤 알림을 되넣으면 다음 tick이 곧바로 다시 열려 같은 판정을 되풀이한다(r2 리뷰 지적 3). 실행 중 curate가 있으면 판정은 알림을 소비하지 않고 `mergeMu`도 잡지 않은 채 돌아간다(`curator.go:33-36`).
   - 쌍 append를 보호하는 잠금(`sync.lock`)과 잠금 해제 직전의 재판정을 보호하는 잠금(`curate.lock`)이 다르면 두 동작이 직렬화되지 않는다. 그래서 재판정이 끝난 뒤, 해제하기 전에 붙은 쌍은 어느 엔진의 판정에도 걸리지 않을 수 있다. 경합으로 알림을 버린 append 엔진과 이미 "대상 없음"으로 판정한 잠금 보유 엔진 양쪽에서 모두 빠지기 때문이다(r4 리뷰 지적 1).
6. 처음 채울 공용 자료의 규모(관찰, 2026-10-26): Theora implementer log는 553줄이고 implementer `*.pairs.md` 합은 약 1.1 MB다(파일 목록 크기 합). reviewer log는 1줄이다. batch 전부를 한 run에 넣을 수 없으므로 상한이 필요하다. 근거: `.theora/lessons/`에 `digest-258.md` 다음 보관판이 `digest-418.md`다. 즉 한 curate run이 160쌍을 접어 게시했다. 이 관찰을 넘는 batch는 없었다. 상한이 있으면 새 쌍이 붙어도 batch through가 바뀌지 않는다. 그래서 G-406처럼 through만으로 실패 batch를 가리면 새 쌍으로 차단이 풀리지 않는다(r2 리뷰 지적 2).
7. curator 계약은 로컬 자료만 안다(`roles/curator/agent.md:3`). 유형 id는 각 curator가 자유롭게 붙이는 snake_case이며 프로젝트 사이에 같은 뜻을 보장하지 않는다(`agent.md:28`). 그래서 id·별칭 비교로는 프로젝트마다 다르게 이름 붙은 같은 양상을 가릴 수 없다(r1 리뷰 지적 3). 쌍에는 출처 프로젝트가 있지만(§3의 key), 지금 digest 형식에는 유형이 어느 프로젝트 쌍을 담았는지 적는 줄이 없다(`12-roles.md:183`). 두 digest는 서로 다른 때 갱신되므로, 어떤 대응 규칙도 한쪽이 따라잡기 전의 차이를 남긴다(r2 리뷰 지적 1, §0 결정). 현재 안내 문단은 "past reviews of this repository"다(`.theora/lessons/digest.md:4`).
8. 선택은 digest 하나의 유형만 다룬다. `splitLessonTypes`(`lessons.go:131-143`)는 When 외의 줄을 해석하지 않는다. note(`lessons.go:30-42`)에는 자료 출처를 가리는 필드가 없다.
9. DESIGN·TESTS 문장이 새 동작과 어긋나게 된다: `12-roles.md:157`, `:159`, `:163`, `:167`, `:171`, `:175`, `:177`, `:179`, `:181`, `:183`, `:189`, `02-dependencies.md:27`, `05-storage.md:288`, `docs/core/TESTS.md:143`, `:146`, `:147`.

## 2. 흐름과 소유

1. host가 프로젝트 엔진을 만들 때 `Deps.SharedLessonsDir = <홈>/lessons`를 넣는다(`engine_host.go`의 `enter`, `ProjectKey`를 넣는 자리). `SharedLessonsDir`나 `ProjectKey`가 비면 그 엔진은 공용 교훈을 쓰지도 읽지도 않는다. 테스트·단독 조립은 지금과 같다.
2. 쌍을 기록한 엔진과 시작 reset이 자기 프로젝트 log를 공용 log로 맞춘다(§3).
3. 공용 log에 자기 쌍을 하나 이상 낸 엔진은 공용 batch 아무것이나 접을 수 있다. 한 번에 한 엔진만 접는다. 잠금을 쥔 엔진은 append와 직렬화된 해제 재판정으로 남은 공용 작업의 다음 알림을 책임진다(§4).
4. prepare·독립 리뷰가 프로젝트 digest와 공용 digest를 합쳐 고르고, 자기 쌍이 든 공용 유형은 뺀다(§5).
5. 파일 소유.
   - 공용 디렉터리의 `log`·`pairs.md`는 §3 동기화만 append한다.
   - `digest.md`·`digest-<n>.md`·`failed`는 공용 curate만 쓴다.
   - 새 표·이벤트 종류·설정 키는 없다. `failed`는 §4-5의 이유로 둔다.

## 3. 쌍 공유

1. 동기화 `shareLessons`는 자료 둘(implementer: 프로젝트 `lessons/` → 공용 `lessons/`, reviewer: `lessons/reviewer/` → 공용 `lessons/reviewer/`)을 같은 규칙으로 다룬다.
   - 프로젝트 log의 id를 log 순으로 읽는다. 공용 log에 `<ProjectKey>/<id>` 줄이 없는 것만 차례로 기록한다.
   - 기록 순서는 지금과 같다. 공용 `pairs.md`에 그 id가 없으면 본문을 먼저 append하고, 그다음 공용 log에 한 줄을 쓴다.
   - 본문은 프로젝트 쌍의 본문 그대로이고 첫 줄만 `## <ProjectKey>/<id>`로 바꾼다.
   - 같은 key·id는 다시 쓰지 않는다. 그래서 여러 번 불러도 결과가 같다(멱등).
2. 공용 디렉터리의 `sync.lock`을 **기다리는** 잠금 `codex.LockFile`로 잡는다. 경합은 건너뛰기가 아니라 대기다.
   - 그래서 동시에 시작한 엔진도 각자 reset에서 자기 쌍을 빠짐없이 채운다.
   - 잠금을 쥔 동안에는 파일 읽기와 append만 한다. 네트워크·모델 호출·`mergeMu`·`curate.lock` 획득은 없으므로, 기다리는 시간은 다른 엔진의 동기화 한 번 또는 해제 재판정 한 번(§4-4)이다.
   - 잠금 함수는 엔진의 unexported 필드로 두고 기본값은 `codex.LockFile`이다. 테스트가 도착 신호를 받으려고 바꾼다. §4-4의 해제 재판정도 같은 필드로 `sync.lock`을 잡는다.
   - 잠금 대기는 호출자의 ctx로 끝난다. 엔진 정지로 대기가 취소되면 다음 시작 reset이 채운다.
3. 부르는 자리. 같은 프로젝트의 writer와 겹치지 않도록 쌍을 쓰는 자리에서는 `mergeMu` 안에서 append 직후 부른다.
   - Task 병합 기록: `recordLessons`. `merge.go:79`와 `pull_landing.go:378` 두 경로 모두 해당한다.
   - R 기록: `appendReviewLessons`.
   - D 기록: `recordDefectLessons`.
   - 시작 reset의 `resetCurator`(`curator.go:246`): 알림을 넣기 전에 run ctx로 부른다. reset은 첫 tick 전이라 같은 프로젝트 writer가 없다. 이 호출이 이미 쌓인 쌍을 처음 채운다(결과 1).
4. 실패(읽기·쓰기 오류, ctx 취소)는 `shared lesson sync failed` WARN으로 남긴다. 프로젝트 쌍 기록과 그 결과는 바꾸지 않는다. 다음 기록이나 시작 reset이 1의 차집합 규칙으로 빠진 id를 채운다.

## 4. 공용 curate

1. 자료는 네 개이고 고정 순서는 `implementer`, `reviewer`, `shared-implementer`, `shared-reviewer`다. 공용 두 자료의 디렉터리는 `SharedLessonsDir`와 그 `reviewer/`다.
2. 공용 batch는 프로젝트 batch와 같은 `curatorDirectory` 규칙을 쓴다. 다른 점은 셋이다.
   - log 순으로 최대 160쌍만 담는다(§1-6의 관찰). through는 `이전 through + 담은 수`다. 20쌍 미만이면 대상이 아닌 규칙은 같다.
   - batch는 snapshot 때의 공용 log 줄 수(`log end`)도 함께 가진다. 프로젝트 자료는 through가 곧 log end다.
   - 대상 Task는 batch와 무관하게 **공용 log 전체**에서 id가 `<자기 ProjectKey>/`로 시작하는 마지막 쌍의 task다. 공용 log에 자기 쌍이 하나도 없는 엔진은 공용 자료를 후보로 넣지 않고 `curate.lock`도 시도하지 않는다.
   - 그래서 쌍을 낸 프로젝트의 엔진은 다른 프로젝트 쌍만 든 batch도 접는다. 공용 log에 새 쌍을 append한 엔진은 늘 자기 쌍을 가지므로, 공용 batch가 due가 될 때마다 접을 수 있는 엔진이 적어도 하나 있다.
3. 시작 판정(`checkCurator`). 기존 조건(알림·역할·ancillary·canStart·빌드/교체 대기·`mergeMu.TryLock`)을 지난 뒤, 자기 쌍이 있는 엔진만 `curatorInput` 전에 공용 디렉터리의 `curate.lock`을 `TryLockFile`로 잡아 본다.
   - 잡았을 때만 공용 두 자료를 후보로 넣는다.
   - 잡지 못하면 공용 자료만 후보에서 빼고 프로젝트 batch 판정은 그대로 한다. 알림은 되넣지 않는다. 남은 공용 작업의 다음 알림은 잠금을 쥔 엔진의 해제 재판정이 책임지므로(§4-4), `unlockMerge`의 자기 wake와 맞물려 tick이 되풀이되지 않는다.
   - 공용 run을 열지 않으면 판정 직후 §4-4의 절차로 잠금을 놓는다. 공용 run을 열었으면 그 run을 닫은 뒤 같은 절차로 놓는다(`runCurator`의 `closeStage`와 §4-5의 `failed` 기록 뒤, `startCurator` 실패 경로 포함).
4. 잠금을 놓을 때의 재판정. `curate.lock`을 쥔 엔진은 잠금을 놓을 때 다음 순서를 지킨다.
   - (1) `sync.lock`을 기다려 잡는다(§3-2와 같은 잠금 함수).
   - (2) 그 아래에서 공용 두 자료의 시작 대상 여부(§4-2의 20쌍 기준과 §4-5의 실패 차단)를 다시 계산한다.
   - (3) 하나라도 대상이면 자기 엔진에 curate 알림을 넣는다(`lessonsDue`).
   - (4) `curate.lock`을 놓는다.
   - (5) 마지막으로 `sync.lock`을 놓는다.
   - 직렬화 이유: 공용 append는 `sync.lock` 아래에서만 일어난다. 그래서 어떤 append든 (2)보다 앞서 (2)가 그것을 보거나, (5) 뒤에 일어난다. 뒤에 일어났다면 append한 엔진의 다음 tick이 `curate.lock`을 잡는다. 그 사이 다른 엔진이 잡았다면 그 엔진의 해제 재판정 (2)가 이 append보다 뒤이므로 그것을 본다. 그래서 경합으로 알림을 버린 append의 쌍도 반드시 한 엔진의 재판정에 걸린다.
   - 잠금 순서는 언제나 `curate.lock` → `sync.lock`이다. 동기화 쪽은 `curate.lock`을 잡지 않으므로 교착이 없다. (1)의 대기는 다른 엔진의 동기화 한 번이다.
   - (1)의 대기가 ctx로 끝나 재판정을 못 하면, 대상 여부와 무관하게 자기 알림을 넣고 `curate.lock`을 놓는다. 다음 tick이 한 번 더 판정할 뿐이며, ctx 종료는 엔진 정지이므로 되풀이되지 않는다.
   - 이 엔진은 자기 쌍이 있으므로 어느 공용 batch든 접을 수 있다. 그래서 다른 엔진이 경합으로 뺀 공용 작업은 잠금을 쥔 엔진의 이 알림으로 이어진다.
   - 공용 run 성공 뒤 남은 batch가 있으면 다음 batch로 이어진다. 처음 채운 553쌍은 160·160·160·73쌍 네 run으로 접힌다.
   - 공용 run이 failed로 닫힌 뒤, run 중에 새 공용 쌍이 붙었으면 다시 대상이 되므로 알림이 들어간다. 새 쌍이 없으면 대상이 아니므로 알림이 없다.
   - 순환 선택이 프로젝트 batch를 골라 공용 run을 열지 않았으면, 공용이 대상인 채로 잠금을 놓으므로 알림이 들어간다. 그 알림은 실행 중인 프로젝트 curate가 닫힐 때까지 소비되지 않고 남는다(`curator.go:33-36`). 닫힌 뒤의 tick에서 순환이 공용을 고른다.
   - 대상이 없으면 알림을 넣지 않는다. 그래서 잠금 해제가 무한 tick을 만들지 않는다.
   - 엔진이 잠금을 쥔 채 멈추거나 그 프로젝트가 등록에서 빠지면, 그 run은 interrupted로 닫히고 OS가 잠금을 푼다. 이때는 재판정이 없다. 남은 공용 batch는 쌍을 낸 엔진의 다음 curate 알림(자기 쌍 기록·시작 reset·자기 성공 재알림)에서 이어진다. 다른 엔진을 직접 깨우는 경로는 두지 않는다(§8-4). 빠진 프로젝트의 쌍도 그대로 남아 다른 엔진이 접는다.
   - 쌍을 낸 모든 프로젝트가 빠졌다면 접을 엔진이 없다. 그때는 처리할 새 쌍도 없으므로, 다른 프로젝트가 처음 쌍을 내는 순간 그 엔진이 남은 batch를 모두 이어서 접는다.
5. 실패 차단. 공용 자료의 기록은 run을 연 프로젝트 DB가 아니라 공용 디렉터리의 `failed` 파일에 둔다. 공용 batch는 여러 프로젝트 DB의 run이 이어서 다루므로, 프로젝트 DB 기록으로는 다른 엔진이 같은 실패 batch를 다시 열기 때문이다.
   - 내용은 실패한 batch의 `<through> <log end>` 정수 두 개 한 줄이다.
   - 지금 batch의 through와 log end가 둘 다 같을 때만 대상이 아니다. 새 공용 쌍이 하나라도 붙으면 log end가 바뀌어 다시 대상이 된다. 상한 때문에 through가 그대로여도 마찬가지다.
   - 공용 run이 failed로 닫히면 `curate.lock`을 쥔 채 `failed`를 쓰고, succeeded로 게시하면 지운다. interrupted는 건드리지 않는다.
   - 프로젝트 두 자료는 지금처럼 DB 기록(G-406)을 쓴다. 프로젝트 자료는 through가 곧 log end라서 같은 규칙이다.
6. 선택. 대상이 여럿이면 고정 순서에서 전역 마지막 curate run(이 엔진 DB, note material)의 자료 다음부터 차례로 처음 만나는 대상을 고른다. 마지막 run이 없으면 순서의 처음부터 본다. 프로젝트 두 자료만 대상이면 지금의 "다른 쪽 먼저"와 같은 결과다. 자료별 최근 run 조회는 프로젝트 두 자료를 찾으면 멈추는 지금 규칙을 유지하고, 전역 마지막 자료는 네 자료 중 무엇이든 읽는다.
7. run note는 `{"material": "shared-implementer"|"shared-reviewer", "through": <n>}`이다. packet은 지금 형식에 `Material: shared-implementer|shared-reviewer`를 쓰고, 현재 digest 자리에는 공용 digest를 넣는다.
8. 공용 digest 형식은 프로젝트 digest 형식에 줄 하나를 더한다.
   - 각 유형은 자료별 세 줄 다음에 `- Projects: <key>, <key>` 한 줄을 반드시 가진다. 그 유형에 접힌 쌍(이번 batch와 이전 판에서 센 쌍 모두)을 낸 프로젝트 key의 목록이다. 이어서 선택 `- Merged:`를 둔다.
   - 유형을 합치면 Projects를 합집합으로 한다. 이전 판의 key는 지우지 않는다.
   - 공용 자료의 `checkDigest`는 기존 검사에 다음 셋을 더한다. 거절은 기존처럼 같은 run에 이유를 돌려 재제출하게 한다.
     - (1) 모든 유형에 Projects 줄이 정확히 하나 있고 key가 하나 이상이다.
     - (2) 이번 batch 쌍의 모든 key가 적어도 한 유형의 Projects에 있다.
     - (3) Projects의 key는 모두 공용 log의 through까지 쌍 id에 나온다.
   - 이 검사는 프로젝트가 통째로 빠지거나 없는 key가 끼는 것을 막는다. 쌍마다 유형 배정이 맞는지는 curator 분류에 맡긴다.
   - 게시는 기존 `replaceDigest`를 공용 디렉터리에 쓴다(`curate.lock`을 쥔 동안).
9. curator 계약 `roles/curator/agent.md`에 공용 자료 절을 더한다.
   - 쌍 id는 `<project key>/<id>`이고 여러 프로젝트에서 온다.
   - 유형 문장(When·Don't·Fix, 또는 When·Look·Where)과 안내 문단에는 프로젝트 이름·경로·제품 고유 구성요소·프로토콜 이름을 쓰지 않는다. 어느 저장소에서도 성립하는 실패 양상과 실천으로 옮긴다.
   - 각 유형의 `- Projects:`에는 그 유형에 접은 모든 쌍의 key를 빠짐없이, 합칠 때는 합집합으로 적는다.
   - through·형식·count·Merged 규칙은 기존과 같다.

## 5. 교훈 주입

1. `readRoleLessons`는 지금의 프로젝트 digest(역할별 디렉터리)와 `SharedLessonsDir`의 같은 역할 digest를 읽는다.
   - 공용 digest가 없으면(not exist) 조용히 프로젝트만 쓴다.
   - 공용 digest를 읽지 못하거나 첫 줄이 틀리면 `lessons skipped` WARN(공용 사유)을 남기고 프로젝트만 쓴다.
2. 가림. 공용 유형의 `- Projects:`에 자기 `ProjectKey`가 있으면 그 유형을 후보에서 뺀다(§0 결정).
   - 자기 쌍은 자기 프로젝트 digest의 어떤 유형에 접히므로, 이 공용 유형의 실패 양상은 프로젝트 유형으로 들어 있거나 다음 프로젝트 curate에서 들어간다. 이름 비교는 하지 않는다.
   - 남은 공용 유형과 프로젝트 유형을 한 목록으로 기존 `pickLessons`(Jev 판정, 임계 0.7, 정렬, fallback 12,000 rune)에 넘긴다.
   - 공용 유형의 Jev 질문 id와 note `types`의 값은 `shared/<id>`로 써서 프로젝트 id와 겹치지 않게 한다.
   - 지시에 붙는 공용 유형 글에서는 `- Projects:` 줄을 뺀다.
3. 안내 문단은 프로젝트 digest가 있으면 그 안내를, 없으면 공용 안내를 쓴다.
4. note `lessons_given`에 `shared_digest`(공용 첫 줄 through, 없으면 빈 값)와 `shared_types`(고른 공용 유형의 원래 id, 없으면 빈 배열)를 더한다. 고정 규칙(prepare note를 attempt 동안 쓰고 첫 review note를 다음 review run에 복사)은 그대로라서 공용 글도 같은 attempt 안에서 바뀌지 않는다.
5. reviewer에게는 공용 reviewer digest만, implementer에게는 공용 implementer digest만 준다. `# Lessons from the same files`는 지금처럼 자기 프로젝트 쌍에서만 고른다.

## 6. 실패 경로와 경계

1. 갱신 시차(§0 결정으로 받아들임). 두 digest는 따로 갱신되므로 출처 가림에는 두 방향의 시차가 있다. 모두 해당 curate가 다음 batch를 접으면(새 쌍 20개 미만 동안) 사라진다.
   - (a) 프로젝트 B의 새 쌍이 공용 log에만 있고 아직 공용 digest에 접히지 않았으면, 다른 프로젝트 쌍으로만 된 공용 유형이 B의 같은 양상 프로젝트 유형과 함께 B에 들어갈 수 있다(중복).
   - (b) B의 새 쌍이 공용 digest에는 접혔지만 B의 프로젝트 digest에는 아직 없으면, 그 쌍이 든 공용 유형은 B에서 가려지고 그 양상은 B 프로젝트 유형에도 아직 없다(숨김).
2. 엔진이 동기화 중에 끝나면 줄 단위 append라 다음 동기화가 빠진 id를 채운다. 본문만 쓰이고 log 줄이 없는 상태는 기존 규칙처럼 본문을 다시 쓰지 않고 log만 더한다.
3. 프로젝트 이름 변경은 같은 key다(경로 hash). 경로를 옮기면 새 key가 되어 그 프로젝트 쌍이 새 key로 한 번 더 들어간다. 이 경우는 자동으로 합치지 않는다.
4. 공용 curate는 다른 프로젝트 쌍 본문을 그 엔진의 curator provider로 보낸다. curator 역할 설정은 홈 설정 하나이므로(`docs/core/design/11-config.md:120`) 지금 curator가 받는 자료와 같은 provider·계정 경로다.
5. 공용 digest가 커지면 Jev 질문 수가 남은 공용 유형 수만큼 는다. 판정 비용 상한·월 상한 규칙(§12 판정)은 바꾸지 않는다.
6. 잠금을 쥔 엔진이 멈추거나 빠진 직후(§4-4 마지막 두 항목)에는, 쌍을 낸 엔진에 다음 curate 알림이 올 때까지 공용 처리가 쉰다. 시간 기반 재시도나 다른 엔진을 깨우는 경로 없이 사건 기반 wake만 쓰려고 받아들이는 경계다. 정상 실행 중에는 §4-4의 직렬화로 이런 쉼이 생기지 않는다.

## 7. DESIGN 수정

- §12.7 쌍 기록(`12-roles.md:157`, `:159`): 공용 디렉터리 동기화 규칙(§3)을 더한다. — `shared-pairs`
- §5(`05-storage.md:288`): 공용 log·pairs·digest·`failed`가 홈 `~/.theora/lessons/`에 있음을 더한다. — `shared-pairs`
- §12.7 Digest run(`12-roles.md:171`, `:175`, `:177`, `:179`, `:181`, `:183`, `:189`): 현재 규칙으로 고쳐 쓴다. 대상은 네 자료, 공용 batch 상한과 log end, 대상 Task, `curate.lock` 경합 규칙과 `sync.lock` 아래의 해제 재판정, `failed` 기록, 순환 선택, Projects 줄과 그 검사다. — `shared-curate`
- §2.1(`02-dependencies.md:27`): "교훈 digest는 curator가 로컬 …에 작성" 문장을 프로젝트 digest와 홈 공용 digest로 고친다. — `shared-curate`
- §12.7 선택(`12-roles.md:163`, `:167`): 공용 유형 합치기·출처 가림과 그 시차·`shared/` 질문 id·안내 문단·note 필드를 더한다. — `shared-pick`
- `docs/core/TESTS.md:143`, `:146`, `:147`: 각 Task가 더한 사례를 해당 줄에 반영한다.

## 8. 제외

1. 프로젝트 digest 형식과 프로젝트 curate 규칙(20쌍 기준, 상한 없음, DB 실패 기록) 변경.
2. 같은 파일 쌍을 다른 프로젝트에 주는 일.
3. 교훈을 보여 주거나 고르는 새 콘솔 화면, 공용 교훈을 끄는 설정.
4. 시간 기반 재시도·backoff, 다른 엔진을 직접 깨우는 경로.
5. 공용 digest 품질의 기계 판정(Theora 고유 낱말 자동 검출)과 쌍별 유형 배정의 기계 검증. 착륙 뒤 사람이 확인한다(§0 관찰 c).
6. 기존 프로젝트 digest를 공용 digest의 입력으로 쓰는 일(사람이 고르지 않음). 이름이나 의미 판정으로 프로젝트·공용 유형을 대응시키는 규칙, 프로젝트 curator가 같은 양상을 표시하는 방식(§0 결정에서 고르지 않음).
7. 경로를 옮긴 프로젝트의 key 합치기(§6-3).
8. gate 명령·Task `checks` 추가. 완료 조건 테스트는 기존 gate가 실행한다.

## 9. Task

1. **`shared-pairs` — 프로젝트 교훈 쌍을 홈 공용 log로 모은다** (~240) — 이 설계 §0–§3, §6, §7, DESIGN §3, §5, §12.7. Gaps: 1, 2, 3, 4, 9. Completion-condition tests: `TestCuratorDigest`(`core/engine/contracts_test.go`)에 사례를 더하며 실행은 기존 gate가 한다. (a) `SharedPairsCopy`: implementer 쌍 3개와 reviewer 쌍 1개가 있는 프로젝트를 `SharedLessonsDir`(임시 홈)·`ProjectKey="project:a"`로 reset한다. 공용 `log`와 `reviewer/log`에 `project:a/<id>`가 프로젝트 log 순서로 들어간다. 공용 `pairs.md` 본문은 첫 줄만 바뀌고 나머지가 같다. 다시 reset해도 두 공용 log의 줄 수가 그대로다. (b) `SharedPairsMerge`: fixed disposition이 있는 Task를 실제 병합 경로로 병합하면 같은 병합에서 프로젝트 log와 공용 log 모두에 그 id가 생긴다. 같은 공용 디렉터리를 쓰는 두 fixture(`project:a`·`project:b`)가 같은 지역 id `L5.0`을 기록하면 공용 log에 두 줄이 따로 있다. (c) `SharedPairsStartRace`: 기존 쌍이 있는 두 fixture(`project:a`·`project:b`)가 같은 공용 디렉터리를 쓴다. 테스트가 `sync.lock`을 쥔 채 B의 reset을 goroutine으로 시작하고, 엔진의 잠금 함수 필드를 도착 신호를 보내는 함수(안에서 `codex.LockFile` 호출)로 바꿔 B가 잠금을 기다리는 것을 확인한다. 그다음 잠금을 놓고 A를 reset한다. 두 reset이 끝난 뒤 추가 기록·재시작 없이 두 프로젝트의 모든 쌍이 공용 두 log에 정확히 한 번씩 있다. 경합에서 건너뛰는 구현이면 도착 신호가 오지 않거나 B의 쌍이 빠져 실패해야 한다. (d) `SharedLessonsDir`가 빈 엔진은 공용 디렉터리에 파일을 만들지 않는다. `TestEngineHost`(`cmd/theora/engine_host_contract_test.go`)에 하위 사례 `shared lessons home`을 더한다: host가 등록 프로젝트 둘에 넘긴 `Deps`의 `SharedLessonsDir`가 모두 `<home>/lessons`이고 `ProjectKey`는 서로 다르다. Allowed paths: `core/engine/types.go`, `core/engine/lessons_pairs.go`, `core/engine/lessons_shared.go`, `core/engine/curator.go`, `core/engine/contract_lessons_shared_test.go`, `core/engine/contracts_test.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_contract_test.go`, `docs/core/design/12-roles.md`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`. touches: `core/engine/types.go`, `core/engine/lessons_pairs.go`, `core/engine/lessons_shared.go`, `core/engine/curator.go`, `cmd/theora/engine_host.go`, `docs/core/design/12-roles.md`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — why: 교훈 쌍이 프로젝트 안에만 쌓여 다른 프로젝트가 같은 실수 유형을 배울 원자료가 없다. what: 모든 프로젝트의 쌍이 이미 쌓인 것까지, 동시 시작에서도 빠짐없이 홈 공용 log·pairs에 key가 붙은 id로 한 번씩 들어간다. how: host의 `enter`가 넣는 `ProjectKey`·홈 경로, 기존 쌍 기록 자리의 `mergeMu`, `appendLessonFile`, 기다리는 `codex.LockFile`, 시작 reset의 `resetCurator`.

2. **`shared-curate` — 공용 쌍을 공용 digest로 접는다** (~300) — 이 설계 §0–§2, §4, §6, §7, DESIGN §2.1, §3, §12.7, §15.3. Gaps: 4, 5, 6, 7, 9. Completion-condition tests: `TestCuratorDigest`에 사례를 더한다. (a) `SharedDigestBatches`: 공용 log에 자기 key 쌍 350개를 두고 알림 하나를 넣은 뒤 tick을 거듭한다. 테스트가 알림을 더 넣지 않아도, 잠금 해제 때의 재판정 알림만으로 shared-implementer run이 note through 160, 320, 350 순서로 셋 생겨 succeeded로 끝난다. 각 packet에는 `Material: shared-implementer`와 정확히 그 구간의 쌍만 있다. 공용 디렉터리에 `digest.md`(through=350)와 `digest-160.md`·`digest-320.md`가 생긴다. 프로젝트 `digest.md`는 그대로다. 마지막 run 뒤에는 알림이 남지 않는다(`len(curateDue)==0`). 상한을 없애면 첫 run이 350쌍을 받아 실패해야 한다. (b) `SharedCurateHandoff`: 두 fixture A(`project:a`)·B(`project:b`)가 같은 공용 디렉터리를 쓰고, 공용 log는 A 쌍 160개 다음 B 쌍 20개이며 프로젝트 batch는 due가 아니다. 두 엔진에 알림을 넣는다. A의 tick이 through 160 run을 연다. 그 run이 도는 동안 B의 tick은 run을 열지 않고 `len(curateDue)==0`이다(알림을 되넣지 않음). 그 뒤 B를 다시 tick해도 B의 mergeMu 판정이 일어나지 않는다. A의 run이 끝나면 A의 해제 재판정 알림으로 A의 다음 tick이 through 180 run을 연다. 두 DB를 합쳐 공용 run은 정확히 둘이다. 경합에서 알림을 되넣는 구현이면 B의 `len(curateDue)`가 1이 되어 실패해야 한다. (c) `SharedCurateReleaseRace`: A·B가 같은 공용 디렉터리를 쓰고 미처리 공용 쌍은 19개이며 프로젝트 batch는 due가 아니다. A에 알림을 넣고 A의 잠금 함수 필드를 바꿔, A가 해제 재판정을 위해 `sync.lock`을 요청하는 순간 도착 신호를 보내고 테스트의 허락을 기다리게 한다(허락 뒤 `codex.LockFile` 호출). A가 tick해 `curate.lock`을 쥔 채 그 자리에 멈추면, 테스트는 B에 20번째 공용 쌍을 실제 기록 경로로 append한다. 이어 B를 tick해 경합으로 run이 생기지 않고 `len(curateDue)==0`임을 확인한 뒤 A를 허락한다. 그러면 추가 기록·reset 없이 A의 다음 tick이 through 20 run을 연다. 재판정을 `sync.lock` 밖에서 하는 구현이면 도착 신호가 오지 않거나 run이 생기지 않아 실패해야 한다. 같은 순서를 B의 append가 A의 `curate.lock` 해제 뒤에 오도록 바꾸면 B의 다음 tick이 run을 연다. (d) `SharedCurateProjectFirst`: 공용 batch와 프로젝트 batch가 함께 due이고 순환이 프로젝트를 고르면, 공용 잠금을 놓을 때 알림이 하나 남는다. 프로젝트 curate가 도는 동안의 tick은 그 알림을 소비하지 않는다. 프로젝트 run이 닫힌 뒤의 tick이 공용 run을 연다. (e) `SharedCurateDeparted`: B fixture만 있고 공용 log가 다른 key 쌍 160개 다음 B 쌍 20개이면 B가 through 160, 180 run을 차례로 연다. 공용 log에 자기 쌍이 없는 fixture C는 공용 잠금을 시도하지 않고 run을 열지 않는다. (f) `SharedCurateFailed`: 공용 log 350쌍에서 첫 run(through 160)이 failed로 닫히면 공용 `failed`가 `160 350`이다. 같은 디렉터리를 쓰는 다른 fixture에 알림을 넣어도 새 공용 쌍 없이는 run이 생기지 않고 알림도 남지 않는다. 공용 쌍 하나를 더해 351쌍이 되면 through 160 run이 다시 생긴다(through만 비교하는 구현이면 생기지 않아 실패해야 한다). 성공 게시 뒤 `failed`가 없다. 또 failed run이 도는 동안 공용 쌍이 하나 붙었으면, 해제 재판정이 알림을 넣어 다음 tick에 run이 다시 생긴다. (g) `SharedCurateRotation`: 네 자료가 모두 due일 때 전역 마지막 run이 reviewer이면 shared-implementer를, shared-reviewer이면 implementer를 고른다. 기존 G-406 사례(`CuratorSkipsFailedBatch` 등)는 그대로 통과한다. (h) `SharedDigestProjects`: 공용 curator가 다음 판을 내면 각각 이유와 함께 거절되고, 같은 run에서 고친 판은 게시된다: Projects 줄이 없는 유형이 있는 판, 이번 batch의 key 하나를 어느 Projects에도 넣지 않은 판, 공용 log에 없는 key를 적은 판. `roles/curator/agent.md`에는 공용 자료 절(§4-9)이 있다. Allowed paths: `core/engine/curator.go`, `core/engine/curator_spec.go`, `core/engine/lessons_shared.go`, `core/engine/contract_lessons_shared_test.go`, `core/engine/contract_curator_test.go`, `core/engine/contracts_test.go`, `roles/curator/agent.md`, `docs/core/design/12-roles.md`, `docs/core/design/02-dependencies.md`, `docs/core/TESTS.md`. touches: `core/engine/curator.go`, `core/engine/curator_spec.go`, `core/engine/lessons_shared.go`, `roles/curator/agent.md`, `docs/core/design/12-roles.md`, `docs/core/design/02-dependencies.md`, `docs/core/TESTS.md`. deps: `shared-pairs`, `curate-after-swap/curate-timing`.

   brief — why: 공용 쌍은 모여도 프로젝트 무관한 유형 문장으로 정리되지 않으면 다른 프로젝트에 줄 수 없다. 또 접는 엔진과 다음 알림의 주체가 append와 직렬화되지 않으면 처리가 멈추거나 tick이 되풀이된다. what: 쌍을 낸 어느 엔진이든 공용 batch를 160쌍씩 이어 접어 Projects 줄이 있는 공용 digest를 게시한다. 잠금을 놓는 엔진이 `sync.lock` 아래에서 남은 공용 작업을 재판정해 자기 알림을 넣는다. 같은 입력 판본의 실패 batch는 어느 엔진에서도 반복하지 않는다. how: 기존 `checkCurator`·`curatorInput`·`curatorDirectory`·`checkDigest`·`replaceDigest`·`lessonsDue`, G-406의 실패 batch 규칙, `codex.TryLockFile`, shared-pairs의 잠금 함수 필드, curator 계약.

3. **`shared-pick` — 공용 교훈을 implementer·리뷰에 함께 준다** (~240) — 이 설계 §0–§2, §5, §6, §7, DESIGN §3, §7.7, §12.7. Gaps: 1, 2, 7, 8, 9. Completion-condition tests: `TestLessonSelection`(`core/engine/contracts_test.go`)에 `SharedLessonsPick`를 더한다. (a) 프로젝트 digest가 없고 공용 digest에 유형 A·B가 있으며 Jev가 `shared/A` 0.9·`shared/B` 0.2를 주면 prepare 지시 끝 `# Lessons`에 A만 있고 그 글에 `- Projects:` 줄이 없다. note `shared_types=["A"]`, `shared_digest`가 공용 through이고 안내 문단은 공용 안내다. (b) 공용 유형 T1(Projects `project:a`)·T2(Projects `project:b`)·T3(Projects `project:a, project:b`)이 있다. `project:a` 엔진의 프로젝트 digest는 이름이 다른 유형 `torn_write`만 가진다. 이때 `project:a`의 Jev 질문에는 공용 중 `shared/T2`만 있고, `project:b`에는 `shared/T1`만, 쌍이 없는 `project:c`에는 셋 모두 있다. 출처 가림을 없애면 `project:a` 질문에 `shared/T1`이 생겨 실패해야 한다. (c) 프로젝트 유형 `x`와, 자기 key가 Projects에 없는 공용 유형 `x`가 함께 있으면 질문 id `x`와 `shared/x`가 따로 있고 둘 다 통과하면 지시에 둘 다 있다. (d) Jev가 꺼져 있으면 두 자료의 유형을 합친 count 순으로 12,000 rune 안에서 고른다. (e) 공용 digest 첫 줄이 틀리면 공용 사유의 `lessons skipped` WARN이 남고 프로젝트 유형은 그대로 고른다. 공용 digest가 없으면 WARN이 없다. (f) 같은 attempt의 두 번째 implement run과 재시작 뒤에도 같은 note 글을 쓰고, 공용 digest를 바꿔도 그 attempt의 글은 바뀌지 않는다. (g) `SharedLessonsPickLag`(§6-1의 결정된 시차): 공용 log가 A 쌍 160개 다음 B 쌍 20개이고 공용 digest는 through=160(유형 T, Projects `project:a`)이며 B의 프로젝트 digest에는 같은 양상의 다른 이름 유형 U가 있다. 이때 B의 질문에 `shared/T`와 U가 함께 있다. 공용 digest가 B의 쌍을 접어 T의 Projects가 `project:a, project:b`가 된 판에서는 B의 질문에 `shared/T`가 없다. 또 공용 유형 V(Projects `project:b`)가 있고 B의 프로젝트 digest에 그 양상의 유형이 아직 없어도 B의 질문에 `shared/V`가 없다. `TestReviewerLessons`(`core/engine/contract_lessons_pick_test.go`)에 `SharedReviewerLessons`를 더한다: 독립 Task 리뷰·Goal 리뷰에는 공용 reviewer 유형이 들어가고 공용 implementer 유형은 없다. prepare에는 공용 reviewer 유형이 없다. 설계 리뷰·cause에는 공용 교훈도 없다. `# Lessons from the same files`에는 공용 쌍이 나오지 않는다. Allowed paths: `core/engine/lessons.go`, `core/engine/lessons_shared.go`, `core/engine/contract_lessons_pick_test.go`, `core/engine/contracts_test.go`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`. touches: `core/engine/lessons.go`, `core/engine/lessons_shared.go`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`. deps: `shared-curate`.

   brief — why: 공용 digest가 있어도 선택이 자기 프로젝트 digest만 읽으면 교훈 없는 프로젝트는 계속 빈손이고, 이름 비교로는 같은 양상을 가릴 수 없다. what: 자기 쌍이 든 공용 유형을 뺀 나머지가 프로젝트 유형과 한 목록으로 같은 Jev 선택을 거쳐 역할별로 주입되고, 출처가 note에 남으며, 갱신 시차는 결정된 대로 다룬다. how: 기존 `readRoleLessons`·`splitLessonTypes`·`pickLessons`·`lessonsGiven` note와 attempt 고정 규칙, 공용 digest의 Projects 줄.
