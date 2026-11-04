---
description: docs/wiki 위키의 형식 규약, 사서 역할의 요청·실행·commit·게시 흐름, 제출 검사와 사람 페이지 경계, 읽는 역할의 규칙을 설명한다
---

# 프로젝트 위키 (docs/wiki)

각 프로젝트의 `docs/wiki/`에 설계·결정·코드 구조를 담은 Markdown 위키를 쌓고, Goal이 끝날 때마다 사서(librarian) 역할이 고친다. Obsidian vault로 열면 읽히고 그래프로 보이도록 제한된 규약만 쓴다. 근거는 DESIGN §12.11(`docs/core/design/12-roles.md`), §9.4(`09-git.md`)이다.

## 형식 규약

- 위키는 `docs/wiki/` 아래 일반 `.md` 파일이다. 노드는 페이지, edge는 본문의 Obsidian 이중 대괄호 링크 세 형식뿐이다(페이지 이름만, 이름과 별칭을 `|`로 잇기, 이름 뒤에 `#절` 붙이기). 경로·확장자 링크, 블록 참조, embed는 규약에 넣지 않는다.
- 사서 페이지는 첫머리 YAML 머리말 `description:` 한 줄(비어 있지 않고 200 rune 이하)을 둔다. 값은 plain 한 줄, JSON 문자열 문법 큰따옴표, 작은따옴표만 허용하고 태그·앵커·별칭·컬렉션·주석·매핑은 거부한다. 콜론 다음이 공백/탭이거나 값 끝이면 매핑 구분자로 보아 거부하므로 필요하면 따옴표로 감싼다.
- 페이지 이름은 확장자를 뺀 파일 이름이며 `# | [ ] ^ \`와 줄바꿈을 쓰지 않는다. 사서 이름은 하위 폴더와 무관하게 사람 페이지를 포함한 위키 전체에서 대소문자 무시로 유일해야 한다. Obsidian이 이름으로 링크를 풀기 때문이다.
- 목차는 정확한 경로 `docs/wiki/index.md`로 식별하고 이름 유일성에서 빠진다. 사서 페이지는 목차를 이중 대괄호 링크로 가리키지 않는다. 바뀐 목차는 12,000 rune 이하여야 하며, 커지면 분야별 hub 페이지로 나눈다.
- `docs/wiki/.gitignore`는 없을 때만 엔진이 `.obsidian/` 한 줄로 만든다. 변경 이력은 git이 가진다. 페이지는 현재 상태와 이유를 쓰고 옛 동작은 지운다.

## 요청과 실행

1. **요청.** Goal이 done이 되는 두 자리(마지막 Task 병합, Goal review pass)에서 엔진이 done 저장 직전에 `{"wiki_request":"<goal>"}` note를 Goal당 한 번 남긴다 (`core/engine/check.go`가 `Store.RequestWiki`를 부르고 `core/store/wiki.go`가 note를 쓴다, [[task-lifecycle]]). 사서가 꺼져 있어도 요청은 남지만 이미 done인 Goal은 소급하지 않는다.
2. **새 run 조건** (`core/engine/wiki.go`의 `startWiki`): 보조 실행이 허용되고 `roles.librarian`이 설정됐으며 처리 완료도 게시 중도 아닌 요청이 있고 게시 중인 위키 commit이 없을 때 슬롯 밖 worker 하나를 연다. 한 run이 새 요청 전부를 처리하고, 그 Goal을 담았다 실패한 run(중단 제외)이 둘 이상이면 건너뛴다. 시작에 `wiki_goals` note를 먼저 남긴다.
3. **구축 vs 갱신.** main head에 `docs/wiki/index.md`가 없으면 구축 run(저장소 전체와 Goal 설계를 훑어 첫 위키 작성), 있으면 갱신 run이다. packet에는 모드, Main head, Goal id·제목·Task별 병합 commit, 마지막 `Wiki-Base`부터 위키 밖에서 바뀐 경로(최대 400), Goal별 교훈 쌍 원문(합계 12,000 rune), **정리 목록**, 현재 목차가 든다(`core/engine/wiki.go`의 `wikiPacket`). Goal 설계의 경로나 본문은 싣지 않는다. 발행 설계 문서가 없고 완료된 Goal의 설계 문서(`docs/design/`)도 저장소에서 지워졌으므로, 사서는 실행 자료로 주어지는 Goal 설계·교훈과 현재 코드, `docs/core/`의 정본에서 설계의 결과·이유를 읽는다.
4. **작업 장소.** main head를 detach한 `.theora/worktrees/wiki`에서 읽고 쓴다. 쓰기는 `docs/wiki/` 아래 `human/` 제외만, 명령 실행은 없다 (`core/agent/paths.go`의 `checkFileWrite`, `core/agent/wiki.go`의 `wikiWritable`).
5. **제출.** `submit_wiki(summary)`가 `ValidateWiki`를 통과해야 한다. 거절 사유는 tool 오류로 돌아오고 같은 run에서 고쳐 다시 낸다 ([[roles-and-agent-loop]]).

## 제출 검사 (`core/agent/wiki.go`)

`ValidateWiki(before, after map[string]WikiFile)`는 경로→(종류, 내용) 맵 둘을 비교해 **바뀐 경로만** 검사한다. 부작용이 없는 순수 함수다.

- 바뀐 경로는 `docs/wiki/` 아래의 일반 파일 `.md`이고 `human/` 밖이어야 한다. symlink·다른 종류·다른 확장자는 거부된다. 엔진이 만드는 `.obsidian/` 한 줄짜리 새 `.gitignore`만 예외다.
- 더하거나 고친 페이지는 머리말(`wikiHeader`, plain 값 문법 `wikiPlain`)과 이름 규칙을 지키고, 이름이 변경 뒤 tree의 다른 페이지와 겹치지 않아야 한다.
- 링크는 변경 뒤 tree의 페이지 이름을 가리켜야 하고, 지운 페이지 이름을 사서 페이지가 계속 링크하면 거부된다.
- 변경 뒤 tree에 목차가 있어야 하고 바뀌었으면 12,000 rune 이하여야 한다.
- 바뀌지 않은 사람 파일은 형식이나 이름 중복이 어떻든 거부하지 않는다.

`WikiIssues(tree)`는 같은 해석으로 위키 전체를 읽어 사서 페이지의 중복 이름과 끊긴 링크를 **정리 목록**으로 돌려준다. 사람 commit과 게시 시점이 겹쳐 생긴 어긋남을 다음 run이 자기 페이지 이름·링크만 고쳐 해소한다.

비교 입력은 모델 실행 전 base checkout과 제출 뒤 같은 worktree를 같은 API(`gitops.WikiWorktree`)로 읽은 맵이다. Git blob과 checkout의 줄바꿈 표현이 달라도 손대지 않은 파일이 변경으로 오판되지 않게 하기 위해서다 (`core/engine/wiki.go`의 `executeWiki`).

## commit과 게시 (모델 없음)

- **commit** (`gitops.CommitWiki`, `core/gitops/wiki.go`): 통과한 변경만 `Wiki <run id>` commit으로 만든다. 변경이 없어도 처리 표식이 필요하니 빈 commit을 만든다. trailer는 `Wiki-Base:`(읽은 main head), `Wiki-Goals:`(처리한 Goal id, 공백 구분). commit 반환 전에 `refs/theora-wiki/<run id>`로 원본을 고정한다.
- **게시** (`core/engine/wiki_publish.go`의 `publishWiki`): `syncDocuments`가 위키 동기화로 tick마다 merge 잠금 안에서 처리 미완료·미버림 가장 최근 성공 commit을 새 main head 위로 `CherryPickWiki`해 `publishMain`으로 직접 게시한다. 충돌이면 `wiki_dropped` note로 버리고 같은 Goal을 새 run 대상으로 되돌린다(실패 횟수로 세지 않음). 그 밖의 오류는 1분 뒤 재시도한다. gate·독립 리뷰·형식 재검사는 하지 않는다.
- **처리 완료의 정본은 git이다.** main에서 닿는 `Wiki` commit의 `Wiki-Goals`에 Goal id가 있어야 처리됐다. DB의 run 성공이나 열린 PR은 처리 완료가 아니다. 그래서 게시 뒤 결과 저장 전에 엔진이 멈춰도 다시 돌지 않는다.
- 원본 ref는 main trailer로 모든 Goal 처리가 확인되거나 명시적으로 버려질 때만 `ReleaseWiki`로 해제한다 ([[git-and-publishing]]).

## 반복 판정은 입력이 모두 그대로일 때만 건너뛴다

DESIGN §16은 위키 같은 반복 판정이 head가 바뀌었을 때만 git을 묻고 그대로면 0회이기를 요구한다. 엔진 상태는 두 판정이 각자 기억을 갖는다 (필드는 `core/engine/types.go`, 둘 다 `mu` 아래).

- **게시 판정 `wikiSynced`** (`judgeWiki`, `core/engine/wiki_publish.go`): "이 head에서 게시할 위키 run이 없다"를 head 하나로 기억한다. 값이 서 있고 위키 job이 없으면 `WikiHistory`·`ReleaseWiki` 없이 `syncWiki`가 돌아간다. 이 판정은 새 위키 run 시작(`startWiki`가 job을 열면 지움)과 history가 바뀌는 head 이동으로만 달라지므로 head 키로 충분하고 `resetWiki`도 지운다. 게시 대기 run이 있거나 job이 돌고 있으면 기억하지 않는다.
- **시작 판정 `wikiIdle`** (`wikiVerdict{head, requests}`, `startWiki`, `core/engine/wiki.go`): "이 head에서 이 요청 집합은 모두 처리 완료"를 기억한다. 기억은 게시 대기 run이 없고 처리 안 된 Goal이 하나도 없을 때만 세운다. 같은 `(head, requests)`면 `WikiHistory` 없이 돌아간다.

`startWiki`가 게시 대기 run(`pendingWiki`가 돌려주는 성공 commit)을 만나면 기억 없이 돌아간다. 이유는 시작 판정이 head·요청 외에 세 번째 입력인 **대기 run의 존재와 상태**에 달려 있어서다. 게시가 그 run을 올리거나 충돌로 `wiki_dropped`로 버려도 head나 `PendingWiki` 결과는 그대로이므로, 대기 중의 판정을 `(head, requests)`로 기억하면 버려진 Goal이 새 사서 run으로 돌아오지 않는다 (L18977.0, [[review-lessons]]). 회귀는 `core/engine/contract_wiki_publish_test.go`의 `conflict-after-lock` 행(게시가 merge 잠금을 못 잡은 tick에서 시작 판정만 돌고, 다음 tick에 drop한 뒤에도 Goal이 새 run으로 돌아옴)과 `core/engine/contract_wiki_test.go`의 `repeat-idle` 행(게시된 head가 한 번 판정된 뒤 같은 head의 반복 tick은 `WikiHistory`·`ReleaseWiki`를 부르지 않고, main이 움직이면 다시 판정하고 그 head는 또 건너뜀)이다. 이 위키는 테스트를 실행하지 않았다.

## 사람 페이지 경계

`docs/wiki/human/` 아래는 사람 소유다. 사서는 읽고 링크하고 목차에 올릴 수 있지만 더하거나 고치거나 지울 수 없다. 이 약속은 두 겹이다. (1) 사서 commit은 base 대비 `human/`을 바꾸지 않는다(제출 검사). (2) 게시는 git 3-way 병합이라 사람이 쓴 줄을 조용히 덮어쓰지 않는다. 사람이 사서 페이지를 보존하려면 `human/`으로 옮긴다. 옮긴 뒤 사서는 그 파일을 쓰지 않는다.

## 읽는 쪽

implementer·reviewer·cause·advisor·designer 계약(`roles/<role>/agent.md`)에는 같은 뜻의 문단이 있다. 저장소(대화는 프로젝트 checkout)에 `docs/wiki/index.md`가 있으면 판단 전에 자기 `read_file`로 읽고 관련 링크를 따라가며, 코드와 다르면 코드가 맞고, 위키는 사서만 쓴다. 엔진은 목차를 packet에 넣지 않는다. 그래서 읽는 revision은 그 run의 worktree/checkout이고 대화의 바이트 신뢰·주입 감지 경계도 그대로 적용된다. `RoleFiles` 계약 테스트가 문단 존재를 검사한다 ([[gate-and-quality-rules]]).

## 하지 않는 것

대화가 위키에 직접 쓰지 않는다(Goal 설계가 되고 done 때 사서가 담는다). 교훈 digest·비서 메모리·회고 카드 파이프라인은 바꾸지 않으며 사서는 교훈 원문을 읽어 반영만 한다. 판정(Jev)으로 위키 페이지를 고르거나 전용 읽기 도구·콘솔 뷰어·AST 기반 코드 그래프는 만들지 않는다.

## 구현에서 얻은 교훈

숨은 누락, 쓰기 경계, 줄바꿈 변환, symlink, GC 수명 같은 깨진 가정은 [[review-lessons]]의 project-wiki 항목에 정리했다.
