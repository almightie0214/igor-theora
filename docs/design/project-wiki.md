# 프로젝트 지식을 docs/wiki 위키로 쌓고 모든 역할이 읽는다 (project-wiki)

각 프로젝트의 `docs/wiki/`에 설계·결정·코드 구조를 담은 Markdown 위키가 생긴다. 페이지는 `[[이름]]` 링크로 서로 이어진다. 그 폴더를 Obsidian vault로 열면 읽히고 그래프로 보인다. Goal이 끝날 때마다 사서(librarian) 역할이 그 Goal의 설계와 바뀐 코드를 읽어 위키를 고친다. 엔진은 그 변경을 검사해 main에 올린다. 대화·구현·리뷰·Maestro는 일을 시작할 때 자기 `read_file`로 위키 목차를 읽고, 필요한 페이지는 링크를 따라 읽는다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션, 원문):

- "LLM WIKI 같은걸 하나 넣자. obsidian에서도 읽을 수 있는 md wiki 같은걸로. 지식을 쌓고, 지식을 노드화 해서 edge로 연결하고, 그걸 참조할 수 있게끔 하고싶어. 마치 obsidian이나 graphify처럼 말이야."
- 읽는 쪽: "채팅, 구현, 리뷰, 마에스트로까지 다"
- 담는 것: "설계부터 코드 구조까지 전부 다."
- 위치: "각 프로젝트별로 추적되는 docs/wiki/로 가져가자."
- 사람 페이지: "사람이 직접 쓴 페이지도 섞을 수는 있게 하자. 안쓸것같긴 하지만."

이 Goal이 끝나면 다음이 성립한다.

1. **위키 형식(Obsidian에서 읽히는 제한된 규약).**
   - 위키는 프로젝트 저장소 `docs/wiki/` 아래의 `.md` 파일이다.
   - 사서 페이지는 첫머리에 YAML 머리말 `description:`(한 줄, 200자 이하)을 둔다.
   - 노드는 페이지이고, edge는 본문의 `[[이름]]`·`[[이름|별칭]]`·`[[이름#절]]` 세 가지 링크뿐이다.
   - 이름은 확장자를 뺀 파일 이름이다. `# | [ ] ^ \`와 줄바꿈을 쓰지 않는다. 사서는 자기 페이지 이름을 고를 수 있으므로, 사서 페이지 이름은 `docs/wiki` 전체(사람 페이지 포함)에서 대소문자 무시로 하나여야 한다. 그래서 하위 폴더를 써도 Obsidian이 사서 링크를 같은 페이지로 푼다.
   - 목차 `docs/wiki/index.md`는 이름이 아니라 경로로 식별한다. 이름 유일성 규칙에서 빠지며, 사서 페이지는 `[[index]]`로 링크하지 않는다. 그래서 사람이 `index`라는 이름의 페이지를 두어도 구축과 목차 갱신은 막히지 않는다.
   - 그래프는 Obsidian graph view가 그린다.
   - 시작점은 `docs/wiki/index.md` 목차 하나다. 사서가 고칠 때 12,000 rune 이하로 둔다. 이 값은 교훈 선택·메모리 본문이 packet에 넣는 상한과 같은 설계 선택이며 측정값이 아니다. 목차가 커지면 사서가 분야별 hub 페이지로 나누고 목차는 hub를 가리킨다.
   - `docs/wiki/.gitignore`가 없으면 엔진이 `.obsidian/` 한 줄로 만들고, 있으면 아무도 바꾸지 않는다.
   - 변경 이력은 git이 가진다.
2. **담는 것.**
   - 설계와 결정: Goal 설계의 결과·이유, 하지 않기로 한 것
   - 코드 구조: 폴더·패키지·파일의 책임, 주요 타입·함수, 서로 무엇을 부르고 기대는지
   - 그 Goal의 교훈: 리뷰 지적과 수정 쌍
   - 이것들을 서로 링크한다. 페이지는 현재 상태와 이유를 쓰고 옛 동작은 지운다. 근거 파일 경로는 본문에 적는다.
3. **쌓는 시점.**
   - Goal이 done이 되는 두 자리(마지막 Task 병합, goal review pass)에서 엔진이 `wiki_request` note를 Goal당 한 번 남긴다. 두 자리는 착륙 검사 요청을 남기는 자리와 같다.
   - **새 사서 run**은 다음 셋을 모두 만족할 때 슬롯 밖에서 하나 연다. 그 run은 새로 처리할 요청 전부를 한 번에 처리한다.
     - 사서 역할이 설정되어 있다.
     - 결과 4의 처리 완료도 게시 중도 아닌 요청이 있다.
     - 게시 중인 위키 commit이 없다.
   - 그 run의 시작에 처리할 Goal 목록을 `wiki_goals` note로 먼저 남긴다.
   - 그 Goal을 담았다가 실패한 run(중단 제외)이 둘 이상이면 그 요청은 건너뛴다.
   - main head에 `docs/wiki/index.md`가 없으면 그 run은 구축 run이다. 구축 run은 저장소 전체와 `docs/design/`의 발행 설계를 훑어 첫 위키를 만든다. 첫 구축은 사서를 켠 뒤 처음 done이 되는 Goal에서 시작한다. 이미 done인 옛 Goal의 요청은 만들지 않으며, 구축 run이 저장소의 현재 상태로 덮는다.
4. **commit과 게시는 나뉜다.**
   - **run.** 사서는 main head를 detach한 위키 전용 worktree(`.theora/worktrees/wiki`)에서 쓴다. 쓰기는 `docs/wiki/` 아래(`docs/wiki/human/` 제외)만 가능하고 명령 실행은 없다. 끝에 `submit_wiki(summary)`를 호출한다.
   - **commit.** 엔진이 결과 5를 통과한 변경만 그 worktree에서 `Wiki <run id>` commit으로 만든다. 변경이 없어도 `--allow-empty`로 만든다. trailer는 `Wiki-Base: <읽은 main head>`와 `Wiki-Goals: <처리한 Goal id, 공백 구분>`이다. 그 sha를 `wiki_commit` note로 남기면 run은 성공으로 끝난다. 모델의 일은 여기까지다.
   - **게시**는 모델 없이 엔진이 한다. 설계 발행처럼 tick마다, merge 잠금 안에서, 실패하면 1분 뒤 다시 한다.
     - 대상은 처리 완료되지 않았고 버려지지 않은 가장 최근 성공 run의 commit이다. 이것이 "게시 중인 위키 commit"이다.
     - upstream이 있으면 새 main head 위로 cherry-pick해 non-force push한다. hosting PR을 쓰면 그 commit을 만든 run의 branch `theora/wiki/<run id>`에서 설계 발행의 PR 경로를 그대로 쓴다. branch가 run마다 따로라서 branch별 PR 조회가 지난 발행 이력으로 쌓이지 않는다. 열린 PR이 같은 commit을 담고 있고 BEHIND·DIRTY가 아니면 그 PR을 다시 쓰고, 아니면 새 head 위로 cherry-pick해 갱신한다. CLEAN이면 병합한다. 통합 ref도 같은 방식이다.
     - cherry-pick이 충돌하면 그 commit을 `wiki_dropped` note로 버린다. 그 Goal들은 다시 새 run 대상이 되고, 실패 횟수는 쓰지 않는다.
     - PR이 열려 있는 동안에는 새 사서 run이 열리지 않고 실패 횟수도 줄지 않는다.
   - **처리 완료의 정본은 git이다.** main head에서 닿는 `Wiki` commit의 `Wiki-Goals`에 Goal id가 있으면 그 요청은 처리된 것이다. 열린 PR과 DB의 run 성공은 처리 완료가 아니다. 게시 뒤 엔진이 멈춰도 다음 판정은 git을 보므로 다시 돌지 않는다. 게시 중 상태는 note와 git에서 다시 계산되므로 재시작 뒤 이어진다.
   - gate와 독립 리뷰는 거치지 않는다. 설계 commit과 같은 문서 발행이고, 결과 5의 기계 검사가 형식과 사람 페이지를 지킨다.
5. **기계 검사(submit 때, base와 worktree 사이).** 입력은 `docs/wiki` 아래 경로별 (파일 종류, 내용)이다. 검사 대상은 이 변경이 더하거나 고치거나 지운 경로뿐이며, 바뀌지 않은 사람 파일은 형식이 어떻든 검사하지 않는다. 다음을 어기면 거부하고 이유를 돌려준다. 사서는 같은 run에서 고쳐 다시 낸다.
   - 바뀐 경로는 `docs/wiki/` 아래의 일반 파일 `.md`이고 `docs/wiki/human/` 밖이다. symlink, 다른 종류, 다른 확장자는 안 된다. 엔진이 결과 1대로 새로 만드는 `.gitignore`만 예외다.
   - 더하거나 고친 페이지(`index.md` 제외)는 `description` 머리말과 이름 규칙을 지킨다. 그 이름은 변경 뒤 tree의 다른 페이지와 대소문자 무시로 겹치지 않는다. `index.md`도 머리말은 지킨다.
   - 더하거나 고친 페이지의 링크는 변경 뒤 tree의 페이지 이름을 가리킨다.
   - 지운 페이지의 이름은 변경 뒤 tree의 사서 페이지가 링크하지 않는다.
   - 변경 뒤 tree에 `index.md`가 있다. 바뀌었으면 12,000 rune 이하다.

   **사람 쪽 약속은 두 겹이다.**
   - (1) 사서의 commit은 자기 base에 대해 `human/` 아래를 더하거나 고치거나 지우지 않는다. 위 검사로 정확히 지켜진다.
   - (2) 게시는 git 3-way 병합(cherry-pick, PR 서버 병합)으로 하므로 사람이 쓴 줄을 조용히 덮어쓰지 않는다.
     - 사람 commit과 사서 변경이 같은 줄을 건드리면 충돌이다. 직접 게시와 PR 갱신의 cherry-pick 충돌은 결과 4대로 그 commit을 버린다. 서버가 DIRTY로 보는 PR도 갱신 단계에서 같은 cherry-pick을 거쳐 충돌이면 버려진다.
     - 게시가 진행 중일 때 사람이 사서 페이지를 `human/`으로 옮기는 경우는 그 시점 내용을 사람이 가져간 것이다. 겹치지 않는 사서 수정은 다른 동시 편집과 똑같이 git 병합 규칙에 따라 그 파일을 따라갈 수 있고, git 이력에 보인다.
     - 이것은 Task 병합이 사람의 동시 commit과 만날 때와 같은 경계다. Theora는 git 병합 규칙을 바꾸지 않는다.

   이름 중복과 끊긴 링크는 사람 commit과 게시 시점이 겹쳐 생길 수 있다. 이런 품질 어긋남은 다음 run이 고친다. 엔진이 run packet의 **정리 목록**에 넣으며, 이 목록은 같은 검사 함수가 현재 main의 위키 전체를 훑어 찾은 사서 페이지의 중복 이름(사람 페이지와 겹침 포함)·끊긴 링크다. 사서는 자기 페이지 이름만 바꿔 언제나 해소할 수 있다.
6. **사람 페이지.**
   - 사람 페이지는 `docs/wiki/human/` 아래다. 사람은 이곳에 보통 commit으로 페이지를 넣는다. 머리말 형식도 자유다.
   - 사서는 사람 페이지를 읽고, 링크하고, 목차에 올리지만 쓰지는 못한다. 도구 경계와 결과 5 둘 다 막는다.
   - `docs/wiki/human/` 밖의 페이지는 사서 것이다. 사람이 고쳐도 사서가 다음 run에서 덮을 수 있다. 남기려면 `human/`으로 옮긴다. 옮긴 순간부터 사서는 그 파일을 쓰지 않는다(결과 5의 두 겹 약속).
7. **읽기.**
   - 대상 역할 계약(`roles/implementer`·`reviewer`·`cause`·`maestro`·`designer`의 agent.md)에 같은 뜻의 한 문단을 둔다. lane, goal review, 설계 리뷰는 같은 역할 계약을 쓴다. 문단의 내용은 다음과 같다.
     - 이 저장소(대화는 프로젝트 checkout)에 `docs/wiki/index.md`가 있으면, 일을 판단하기 전에 `read_file`로 읽고 지금 일과 관련된 페이지를 링크를 따라 읽는다.
     - `[[이름]]`은 `docs/wiki` 아래 그 이름의 `.md`다.
     - 위키는 코드보다 늦을 수 있으니 서로 다르면 코드가 맞다.
     - 위키는 사서가 쓰며 다른 역할은 고치지 않는다.
   - 엔진은 목차를 읽거나 packet·지시에 넣지 않는다. 각 역할이 자기 `read_file`로 읽는다. 그래서 다음이 기존 규칙 그대로 성립한다.
     - 읽는 revision은 그 run의 worktree나 checkout이다.
     - 대화의 바이트 신뢰·주입 감지·오염 기록(§12.6)이 그대로 적용된다.
     - packet을 따로 만드는 모든 경로가 빠짐없이 같은 규칙을 받는다.
   - 역할 계약은 run마다 고정되는 지시이므로 캐시에도 영향이 없다.
8. **역할 설정.**
   - `roles.librarian`은 checker·retro와 같은 선택 역할이다. 키가 없으면 꺼져 있고, 켜면 빈 칸을 Maestro 값으로 채운다(`optionalRole`의 현재 의미 그대로).
   - 설정 화면의 역할 표에 한 줄로 보인다.
   - 사서 run의 토큰은 예약 Goal `theora-wiki`의 사용량으로 보인다.
   - 착륙 뒤 운영자가 홈 설정에서 켠다.

확인 방법:

- `TestWikiSubmit`(새 계약): 결과 5의 각 거부와 통과. `human/` 아래 변경과 symlink는 거부한다. 바뀌지 않은 형식 불량 사람 파일과 이름이 겹치는 사람 파일은 통과를 막지 않는다. `human/index.md`가 있어도 구축과 목차 갱신이 통과한다. 사서 새 페이지의 이름이 사람 페이지와 겹치면 거부한다. 정리 목록은 중복 이름(사람 페이지와 겹침 포함)과 끊긴 링크를 찾는다.
- `TestRoleTools`(기존 계약에 사례 추가): librarian 도구 목록, `docs/wiki` 밖과 `human/` 아래 쓰기 거부, run 없음.
- `TestRoleConfiguration`(기존 계약에 사례 추가): librarian 생략 시 꺼짐, 켜면 상속.
- `TestWikiCommit`(새 계약): trailer와 빈 commit, `.gitignore`는 없을 때만 생기고 있으면 보존된다, symlink를 종류로 읽는다, 이동한 head 위 cherry-pick과 충돌 오류, main에서 닿는 trailer만 처리로 센다.
- `TestWikiRun`(새 계약): 요청 두 경로, 새 run 조건(게시 중이면 열지 않음), 두 번 실패 건너뛰기, 구축 판별, 정리 목록의 packet 반영, `wiki_goals`·`wiki_commit` note.
- `TestWikiPublish`(새 계약)은 다음을 확인한다.
  - 직접 게시와 이동한 head 위 cherry-pick
  - 충돌 시 버림과 다음 run 대상 복귀
  - PR이 열려 있는 동안 반복 tick·재시작을 해도 모델 run과 실패 횟수가 늘지 않음
  - BEHIND·DIRTY PR 갱신
  - 종료된 지난 위키 PR이 100개 넘게 쌓여도 새 발행이 막히지 않음(run별 branch)
  - 게시 중 사람이 사서 페이지를 `human/`으로 옮기고 같은 줄을 고친 경우: 충돌로 버려지고 사람 줄이 남음. 겹치지 않는 경우: 사람이 쓴 줄은 그대로임
  - 게시 뒤 결과 저장 전 재시작에 다시 게시·생성하지 않음
- `TestRoleFiles`(기존 계약에 사례 추가): 다섯 역할 계약에 결과 7의 위키 문단이 있다.
- 착륙 뒤 운영 관찰(운영자)은 다음과 같다. 증거는 `.theora/evidence/project-wiki/`에 둔다.
  - 홈 설정에서 `roles.librarian`을 켠다.
  - 다음 Goal done 뒤 구축 commit이 main에 들어왔는지 보고, `docs/wiki/`를 Obsidian으로 열어 graph view가 이어진 그래프인지 본다.
  - 그다음 Goal done 뒤 해당 페이지가 고쳐졌는지 본다.
  - 위키 전후 implementer run의 입력 토큰을 `theora usage`로 비교해 목차 비용을 적는다.
  - 사서를 켠 뒤 implementer·reviewer·Maestro·대화 run log에서 `docs/wiki/index.md` 읽기가 보이는 비율을 센다. 낮으면 계약 문단을 고치는 후속 Goal로 다룬다.

## 1. 부족한 것

1. 지식 저장소는 셋이다(`.theora/lessons/`의 교훈, 홈 비서 메모리, `.theora/retro/cards/`). 셋 다 추적되지 않고, 링크가 없고, 각자 한 역할만 읽는다. 설계와 코드 구조를 담는 곳은 없다. 발행 설계 `docs/design/<id>.md`는 Goal마다 따로라서 서로 잇지 않는다.
2. 위키를 쓰는 역할이 없다. 선택 역할은 `"checker"`가 나오는 모든 역할 목록에 등록된다. 그런 자리는 `prepareSpec`, `toolAvailable`, `paths.go`, `core/config`의 `Roles`·`optionalRole`·`roles.go`·`context.go`, `core/engine`의 `stages.go`·`types.go`, `cmd/theora`의 `run.go`·`console_roles.go`, 콘솔 `12-names.js`·`30-models.js`·`32-roles.js`다.
3. "특정 폴더 아래에서만 쓰기" 경계가 없다. `paths.go`의 `checkFileWrite`에서 implementer는 worktree 전체에 쓰고, checker는 worktree 쓰기를 거부하고 `{tmp}`만 쓴다.
4. Goal done 시점의 요청은 착륙 검사(`requestCheck`와 그 두 호출 자리, `store.RequestCheck`·`PendingChecks`)뿐이다.
5. 엔진이 main에 문서를 올리는 경로는 설계 발행(`publishGoalDesign`·`publishDesignPull`·`gitops.CommitGoalDesign`·`LatestDesignHash`)뿐이며 파일 하나·Goal 하나에 묶여 있다. hosting PR 병합(`gitops` hosting의 merge)은 head만 고정하고 서버가 합칠 base는 고정하지 않는다.
6. 슬롯 밖 run 종류는 여러 자리가 직접 열거한다(`"check"` 단계·worktree·background job). 그런 자리는 다음과 같다. runs의 stage CHECK에는 `wiki`가 없다.
   - `core/engine`: `check.go`·`provider.go`·`rebuild.go`의 `readWorkersActive`·`waitingRuns`·`scheduler.go`·`reset.go`의 `resetSideRuns`
   - `core/gitops/maestro.go`의 `maestroPath`
   - `core/store`: `console.go`·`runs.go`·`runs_rebuild.go`·`retro_runs.go`·`design_chats.go`의 `reservedGoals`
   - `cmd/theora/console_execution_view.go`
7. 역할 계약에 위키를 읽으라는 말이 없다. 다섯 역할은 모두 이미 `read_file`을 가진다(`toolAvailable`). 대화의 checkout 읽기는 §12.6의 바이트 신뢰·주입 감지 경계를 지난다.

## 2. 변경

- **역할(`librarian-role`).**
  - `"checker"`가 나오는 1-2의 모든 역할 목록에 `librarian`을 같은 방식으로 더한다.
  - 도구: `read_file`·`list_dir`·`search`는 worktree 전체, `write_file`·`edit_file`·`delete_file`은 `docs/wiki/` 아래(`human/` 제외)만이며 `run`은 없다. 쓰기 경계는 `checkFileWrite`의 역할별 판정 한 곳에 둔다.
  - `submit_wiki(summary)`는 `Spec`의 콜백을 부른다. 결과 5의 검사와 정리 목록은 `core/agent`의 순수 함수다. 입력은 변경 전·후의 경로→(종류, 내용) 맵이다.
  - 계약 `roles/librarian/agent.md`에는 결과 1·2·6, 구축과 갱신, 정리 목록 처리, 목차·hub 운영, 링크 쓰는 법, 현재 상태만 쓰기를 적는다.
  - 엔진 연결은 없으므로 이 Task 뒤에도 엔진은 이전처럼 돈다.
- **commit 도구(`wiki-commit`).**
  - `core/gitops`에 다음을 둔다.
    - commit 또는 worktree의 `docs/wiki` 맵 읽기(git tree mode, worktree Lstat)
    - `Wiki` commit 만들기(trailer, 빈 commit, 없을 때만 `.gitignore`)
    - 주어진 head 위 cherry-pick(충돌은 구별되는 오류)
    - head에서 닿는 `Wiki-Goals` 합집합과 마지막 `Wiki-Base`
  - gitops는 `core/agent`를 import하지 않는다.
- **run(`wiki-run`).**
  - 요청: `requestCheck`의 "다른 Task 모두 done" 판정 뒤, checker 설정과 무관하게 `RequestCheck` 방식으로 남긴다.
  - 새 run 조건은 결과 3이다. 시작은 `startRetro`·`startCheck` 다음의 `startWiki`다.
  - 예약 Goal·Task는 `theora-wiki/wiki`, stage는 `wiki`(§5.1 schema 보충)다. 1-6의 열거 자리마다 `check`와 같이 `wiki`를 더한다.
  - packet은 다음을 담는다.
    - 모드(구축·갱신)
    - Goal마다 id·제목·`docs/design/<id>.md` 경로·Task별 병합 commit
    - 마지막 `Wiki-Base`부터 head까지 `docs/wiki` 밖에서 바뀐 경로(최대 400개, 넘으면 개수 표시)
    - 그 Goal들의 `.theora/lessons/<goal>.pairs.md` 원문(합계 12,000 rune)
    - 정리 목록
    - 현재 `index.md`
  - submit 콜백(base 맵과 worktree 맵), commit, `wiki_goals`·`wiki_commit` note를 둔다.
  - 게시 Task 전까지 성공 commit은 게시 중으로 남아 새 run을 막을 뿐 엔진은 그대로 돈다. 사서는 착륙 뒤 켜므로 중간 상태에서는 돌지 않는다.
- **게시(`wiki-publish`).**
  - 결과 4의 게시 단계: 대상 선택, 직접 게시와 PR 경로(`publishMain`·`publishDesignPull`의 방식과 함수 공유), 충돌 시 버림, retry 시각을 둔다.
  - scheduler의 설계 발행 옆에서 부른다.
- **읽기(`wiki-read`).**
  - 다섯 역할 계약에 결과 7의 문단을 더한다.
  - `designerFileTexts` 등 계약 문구 검사(`roleFileTexts`)에 그 문단을 더한다.
  - 코드 변경은 없다.
- **DESIGN.**
  - §7.3: 사서 도구와 쓰기 경계
  - §12: 다섯 역할이 위키를 읽는 규칙
  - §9.4: `Wiki` commit 형식, 게시, git 정본
  - §11.2: 역할 목록
  - §5: stage, reserved Goal, note
  - §12: 새 절 "Librarian과 위키"
  - TESTS.md: 새 계약 넷과 기존 계약 문장 보충

## 3. 하지 않는 것

- 대화는 위키에 직접 쓰지 않는다. 대화에서 정한 것은 Goal 설계가 되고, Goal done 때 사서가 위키에 담는다. 사용자 checkout에 추적 파일을 만들면 main fast-forward를 막는다.
- 교훈 digest·비서 메모리·회고 카드 파이프라인은 그대로 둔다. 사서는 교훈 원문을 읽어 반영할 뿐이다.
- 판정(Jev)으로 위키 페이지를 고르지 않는다. 엔진이 목차를 packet·지시에 넣지도 않는다. 각 역할이 계약에 따라 `read_file`로 목차를 읽고 링크를 따라간다.
- 그래프 화면·콘솔 위키 뷰어·전용 읽기 도구는 만들지 않는다. Obsidian과 `read_file`이 맡는다.
- AST 기반 코드 그래프 자동 생성(graphify식 기계 추출)은 하지 않는다. 코드 구조 페이지도 사서가 코드를 읽고 쓴다.
- Obsidian의 경로·확장자 링크, 블록 참조(`^`), embed(`![[...]]`)는 이 규약에 넣지 않는다.
- 머리말 값으로 소유를 정하지 않는다. 소유는 경로(`human/`)다.
- 게시 시점의 이름·링크 재검사는 두지 않는다(결과 5의 정리 목록이 고친다).
- git 병합의 rename 처리를 끄거나 서버 병합의 base를 고정하는 장치는 두지 않는다. 사람 쪽 약속은 결과 5의 두 겹이며, Task 병합과 같은 git 병합 경계를 따른다.
- 이미 done인 Goal의 요청을 소급해 만들지 않고, 사서를 켜는 즉시 구축하는 별도 트리거도 두지 않는다(결과 3). 전환 코드는 없다.
- 슬롯 밖 run 열거 자리를 한 목록으로 합치는 정리는 하지 않는다.
- Task가 `docs/wiki`를 고치지 못하게 막는 등록 검사는 두지 않는다.

## 4. Task

Task 다섯이라 `goal-review`가 자동으로 붙는다. `librarian-role`·`wiki-commit`은 서로 독립이다. `wiki-read`는 G-427 `designer-draft-skill/draft-skill`(같은 설계자 계약 파일을 고치고 계약 상한을 없앰, done)에 기댄다. `wiki-run`은 앞의 둘에, `wiki-publish`는 `wiki-run`에 기댄다. 전체 검사는 gate가 한다. 1-2·1-6의 열거 자리 목록은 예시가 아니다. 각 Task가 코드와 DESIGN(`docs/core/design/`)에서 `checker`·`check`·`retro`를 다시 검색해, 역할 목록(§1.1·§2.1·§11.2·§18.9)과 worker·worktree·단계 목록(§4·§5·§9.3·§15.4)을 같은 Task에서 맞출 대상이다. 기존 계약의 입력 변형은 그 계약의 테스트에 사례로 더한다(DESIGN §3.3).

1. **`librarian-role` — 위키를 쓰는 사서 역할과 변경 검사를 둔다** (production 약 240줄).
   - 읽을 것: 이 설계 §0~3, DESIGN §1.1, §2.1, §3.3, §7.3, §11.2, §12.1, §12.10의 역할·제출 단락, §18.9
   - 코드: 1-2의 역할 목록, `core/agent/paths.go`의 `checkFileWrite`
   - 완료 조건: `TestWikiSubmit`, `TestRoleTools`·`TestRoleConfiguration`의 librarian 사례
   - 리뷰 전 필수 검사: `go test ./core/config/ -count=1`, `go test ./core/agent/ -run ^(TestWikiSubmit|TestRoleTools)$ -count=1`
   - 변경 허용 경로: `core/agent/loop.go`, `core/agent/schema.go`, `core/agent/paths.go`, `core/agent/types.go`, `core/agent/wiki.go`, `core/agent/contract_wiki`, `core/agent/contract_role_tools_test.go`, `core/config/`, `core/engine/stages.go`, `core/engine/types.go`, `cmd/theora/run.go`, `cmd/theora/console_roles.go`, `cmd/theora/console/views.js.d/12-names.js`, `cmd/theora/console/views.js.d/30-models.js`, `cmd/theora/console/views.js.d/32-roles.js`, `cmd/theora/console_account_roles_test.mjs`, `core/lang/`, `roles/librarian/`, `docs/core/design/01-scope.md`, `docs/core/design/02-dependencies.md`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`
2. **`wiki-commit` — 위키 commit·head 이동·처리 판정을 git으로 한다** (production 약 150줄).
   - 읽을 것: 이 설계 §0~3, DESIGN §9.3, §9.4
   - 코드: `core/gitops/goal_branch.go`의 `CommitGoalDesign`·`commitDesignFile`·`LatestDesignHash`·`writeGoalDesign`
   - 완료 조건: `TestWikiCommit`
   - 리뷰 전 필수 검사: `go test ./core/gitops/ -run ^TestWikiCommit$ -count=1`
   - 변경 허용 경로: `core/gitops/wiki.go`, `core/gitops/contract_wiki`, `docs/core/design/09-git.md`, `docs/core/TESTS.md`
3. **`wiki-run` — Goal done마다 사서 run이 검사한 위키 commit을 만든다** (production 약 240줄, deps: `librarian-role`, `wiki-commit`).
   - 읽을 것: 이 설계 §0~3, DESIGN §4(백그라운드 슬롯), §5.1, §5.4, §9.3, §12.10의 요청·정의·실행, §15.4
   - 코드: `core/engine/check.go`의 `requestCheck`·`startCheck`, `core/store/check.go`의 `RequestCheck`·`PendingChecks`, `core/engine/retro.go`의 worktree·run 수명, 1-6의 열거 자리
   - 완료 조건: `TestWikiRun`
   - 리뷰 전 필수 검사: `go test ./core/store/ -count=1`, `go test ./core/engine/ -run ^TestWikiRun$ -count=1`
   - 변경 허용 경로: `core/engine/wiki.go`, `core/engine/contract_wiki`, `core/engine/check.go`, `core/engine/scheduler.go`, `core/engine/provider.go`, `core/engine/rebuild.go`, `core/engine/reset.go`, `core/engine/types.go`, `core/store/`, `core/gitops/maestro.go`, `cmd/theora/console_execution_view.go`, `roles/librarian/agent.md`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/09-git.md`, `docs/core/design/12-roles.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`
4. **`wiki-publish` — 위키 commit을 모델 없이 main에 게시한다** (production 약 150줄, deps: `wiki-run`).
   - 읽을 것: 이 설계 §0~3, DESIGN §4(mode 표의 설계 발행 열), §9.4, §9.5, §15.4
   - 코드: `core/engine/goal_branch.go`의 `publishGoalDesign`·`publishDesignPull`·`retryLater`, `core/engine/scheduler.go`의 설계 발행 호출 자리
   - 완료 조건: `TestWikiPublish`
   - 리뷰 전 필수 검사: `go test ./core/engine/ -run ^TestWikiPublish$ -count=1`
   - 변경 허용 경로: `core/engine/wiki_publish.go`, `core/engine/contract_wiki_publish`, `core/engine/goal_branch.go`, `core/engine/scheduler.go`, `core/engine/wiki.go`, `core/store/`, `docs/core/design/04-execution.md`, `docs/core/design/09-git.md`, `docs/core/design/12-roles.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`
5. **`wiki-read` — 다섯 역할 계약이 위키를 먼저 읽게 한다** (production 0줄. 계약 문단과 계약 문구 검사).
   - deps: `designer-draft-skill/draft-skill`
   - 읽을 것: 이 설계 §0~3, DESIGN §12.1, §12.6의 checkout 읽기 신뢰
   - 코드: `core/agent/contract_role_files_test.go`의 `roleFileTexts`·`designerFileTexts`
   - 완료 조건: `TestRoleFiles`의 위키 문단 사례
   - 리뷰 전 필수 검사: `go test ./core/agent/ -run ^TestRoleFiles$ -count=1`
   - 변경 허용 경로: `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `roles/cause/agent.md`, `roles/maestro/agent.md`, `roles/designer/agent.md`, `core/agent/contract_role_files_test.go`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`
