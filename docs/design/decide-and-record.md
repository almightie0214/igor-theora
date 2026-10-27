# 구현 판단을 기록하고 도구·스킬을 만들어 쓴다 (decide-and-record)

구현자는 Goal 안의 판단·경로 확장을 기록하고 계속하며 개발 보조물을 격리된 후보로 만들어 쓰고, 독립 검토를 통과한 후보만 Task 완료 뒤 홈에서 공유한다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 5번을 검토하고 초안으로 만드는 것이다. 사양 변경이므로 defect_of는 없다. 이 초안은 결정 기록, 경로 확장 질문 제거, 개발용 도구·스킬 작성, 완료 전 격리, 완료 후 공용 게시, 관련 스킬 선택을 다룬다.

요청에서 가져온 결정은 다음과 같다. 결정은 `<project>/.theora/decisions/<goal>/<task>.md`, 공용 스킬은 `~/.theora/skills/<role>/<name>.md`, 공용 도구는 `~/.theora/tools/<name>/`에 둔다. 개발 보조물은 대상 저장소에 commit하지 않는다. 완료 전에는 작성한 구현자 실행 계열만 후보를 쓰며 검토자는 읽기 전용으로 검사한다. 선택된 역할 계약과 홈 공용 스킬을 합치고 같은 이름은 계약이 이긴다. p≥0.7만 목록에 넣되 판정 비활성·실패에는 유효 후보 전체를 넣고 이름순 20개 상한은 없앤다.

완료 상태는 다음 관찰로 판정한다.
- record_decision 뒤 같은 구현 대화가 계속되며 결정 파일과 검토 입력이 같은 기록을 가진다.
- Goal 안의 필요한 경로 확장은 제출 거절·조율자 경로 승인 없이 최종 검토에 도달한다. 사용자 소유 결과·화면·비용·환경·권한 변경은 여전히 질문 대상이다.
- 후보가 다른 Task·프로젝트·lane으로 새지 않는다. 독립 검토의 candidate와 manifest가 모두 일치하고 durable done인 후보만 홈에 게시된다. 검토 뒤 변조한 바이트는 게시되지 않는다.
- 새 run의 스킬 목록과 skill 본문이 위 선택·출처 규칙을 따르고 run 중에는 고정된다.

리뷰 전 필수 자동 확인은 Task별 계약 테스트와 공통 checks `[["go","test","./core/agent","./core/engine","./core/store","-count=1"]]`다. 구현자가 임시 프로젝트·임시 홈·가짜 provider/명령 실행기·주입 시계로 검사하고 후보 gate가 후보 revision에 묶어 검토자에게 전달한다. 전체 검사는 gate가 한다. 실제 운영 홈·DB·자격·네트워크는 쓰지 않는다.

개정 중 위 checks를 실제 재실행했다: `ok .../core/agent 13.791s`, `ok .../core/engine 95.622s`, `ok .../core/store 15.867s`, `[exit 0]`. 실행 전후 확인 head는 `76ef9a32d301281250b6ca8be8ad5d3f34d4e9db`다. 이는 기존 코드의 검사 실행 가능성이지 아직 없는 새 계약이나 전체 gate의 통과가 아니다.

착륙 뒤 운영 관찰은 미실행이다. 운영자가 새 엔진·별도 임시 프로젝트 두 개·임시 홈에서 결정, 후보 작성/격리, 검토, done, 다른 프로젝트의 다음 run 로드를 관찰하고 `.theora/evidence/decide-and-record/`에 실행 revision·결정 파일·후보/게시 digest·run 원문·요약을 남긴다. UI·실제 IME·휴대폰 확인은 요구하지 않는다.

## 1. 부족한 것

1. 구현자 도구는 submit·ask_user·delegate이며 비종료 결정 도구가 없다(`core/agent/schema.go:49-58`). ask_user는 needs_input 종료다(`core/agent/finish.go:54-68`). 담당: decision-record, asset-guidance.
2. 범위 판단을 사전 경로 승인으로 묶은 가정이 쓰기 알림(`core/agent/rules.go:43-53`), 제출의 반복 거절(`core/engine/submit_scope.go:15-54`), 검토의 자동 blocking 문구(`core/agent/packet.go:159-165`)에 함께 있다. 담당: scope-by-decision의 코드, asset-guidance의 계약 전환.
3. 파일 도구는 worktree·lane 루트만 다루고(`core/agent/paths.go:15-59`), run은 임시 인자를 확장해 기존 실행기로 간다(`core/agent/tools.go:485-501`). 홈 전체를 열지 않는 후보 저장·사용 경계가 필요하다. 담당: candidate-save, candidate-use.
4. lane은 부모 Spec에서 시작하지만 별도 run·Sink·TempDir를 갖는다(`core/engine/lanes.go:130-161`). 소유 콜백을 그대로 복사하면 부모로 잘못 기록하거나 형제 후보를 공유할 수 있다. 담당: decision-record, candidate-save, candidate-use.
5. 검토 packet은 Git diff·gate·구현 주장·allowed/adjacent를 조립한다(`core/engine/stages.go:558-584`). 결정 원문과 저장소 밖 후보의 실제 내용/digest를 검토에 묶는 경계가 필요하다. 담당: decision-record, asset-review.
6. 현행 완료는 성공 merge 기록→done→worktree/출력 정리다(`docs/core/design/04-execution.md:141-159`). reset도 임시 자료와 running Task를 다룬다(`core/engine/reset.go:30-71`). 후보를 임시 자료와 분리하고 durable done 뒤 게시해야 한다. 담당: asset-review, asset-publish.
7. 스킬은 한 계약 출처에서 이름순 20개까지만 읽는다(`core/agent/skills.go:225-266`). 이름·설명·본문 검사는 재사용한다(`core/agent/skills.go:278-298`). 담당: skill-select.
8. 교훈 판정은 이미 작업과 조건을 비교하고 점수 누락·범위를 검사한다(`core/engine/lessons.go:216-251`). RequestFrame은 지시·도구 사본을 고정한다(`core/agent/continuation.go:15-41`). 스킬 선택은 이 고정 전에 같은 판정 경계를 써야 한다. 담당: skill-select.
9. 예산 파일 불변 점검은 별도 경계다(`core/engine/line_scope.go:12-40`). 5번은 이를 폐지하지 않는다. 명령 자유 실행은 등록된 G-455의 free-task-run이 담당하며 제목만으로 완료를 가정하지 않는다. 담당: candidate-use의 선행, §7 제외 범위.
10. 계약은 실행마다 소스에서 읽으므로 코드 제공과 계약 전환을 분리해야 한다(`docs/core/design/12-roles.md:5-7`). 빌드 중에도 admission이 계속되고 실패 뒤 다른 판본의 계약을 읽을 수 있다(`docs/core/design/15-engine.md:91-97`). 실행 프로세스의 revision은 BinaryRevision으로 얻으며 파일 교체와 무관하다(`core/engine/rebuild.go:37-57`). Git.IsAncestor도 이미 있다(`core/engine/types.go:83-86`). 구현 Spec은 이어가기에서 첫 packet 대신 Prior와 RoundMessage를 사용한다(`core/engine/stages.go:119-126`, `core/agent/continuation.go:36-41`). 실제 실행 코드 포함 여부와 재진입 시 최신 관측이 필요하다. 담당: scope-by-decision의 실행 관측, asset-guidance의 전환 전 확인.
11. 동일 승인 가정은 외부 구현 세션 안내에도 있다. IMPLEMENTER-BRIEF는 붙여 넣는 메시지에서 변경 허용 경로/딸린 변경을 지시하고(`docs/core/IMPLEMENTER-BRIEF.md:8-13`), DESIGN 장이 경로 밖이면 ask_user로 묻게 한다(`docs/core/IMPLEMENTER-BRIEF.md:18`). 필수 읽기 경로이기도 하다(`docs/core/OPERATOR-BRIEF.md:19`). 기본 역할 파일만 바꾸면 이 소비 경로가 남는다. 담당: asset-guidance에서 같은 정책 전환 시 좁게 수정.

## 2. 결정 기록

`record_decision{situation,choice,reason,paths?}`는 구현자와 lane의 비종료 도구다. 세 글 칸은 공백이 아니어야 한다. paths는 경로 확장 판단에 쓰는 worktree 상대 경로 목록이며 절대 경로·부모 이동·메타데이터 경로를 거부한다. 엔진이 Goal·Task·attempt·round·작성 run·lane·call_id를 붙인다. Goal 안의 기술 선택과 필요한 확장은 스스로 정한다. 사용자 소유 결과·화면·비용·환경·권한 변경은 이 기록으로 승인되지 않으며 기존 ask_user를 남긴다. advisor·비동기 질문은 넣지 않는다.

새 표 없이 기존 events note를 기계 기록으로 쓴다. `(작성 run,call_id)`가 같고 내용도 같으면 같은 결과를 돌려주며 다른 내용은 오류다. event seq로 `D<seq>`를 정해 별도 카운터를 만들지 않는다. Task Markdown은 기록의 seq 순 렌더링이며 실행 계열·상황·선택·근거·paths를 포함한다. 같은 Task의 append/파일 게시를 직렬화하고 임시 파일+rename으로 완성한다. events 뒤 파일 게시 실패는 성공으로 답하지 않는다. 같은 호출 재처리와 reset이 누락 파일을 완결한다. 기록 오류를 무시하고 진행하지 않는다.

검토 packet에는 해당 Task의 현재 후보까지 결정 원문과 작성 실행 계열을 넣고 이전 attempt는 이력으로 구분한다. lane 기록은 실제 lane run에 속하지만 부모 Task 파일과 최종 검토에 포함된다.

## 3. 경로 승인 대신 범위 검토

allowed는 등록 때 계획한 범위, touches는 스케줄 선언으로 유지한다. 카드 검증과 스케줄러는 없애지 않는다. 필요한 확장은 paths와 이유를 결정으로 남기고 진행한다. allowed 밖 또는 adjacent 누락이라는 이유만으로 submit을 거절하지 않는다. 결정 누락도 새 제출 차단 장치로 바꾸지 않고 검토자가 판단한다.

同じ 승인 가정의 코드인 Direction check, submit scope, delegate의 부모 Task allowed 검사, 검토 packet의 자동 blocking 문구는 scope-by-decision에서 바꾼다. 계약·하네스·검토 절차·사람 브리프는 이 Task에서 바꾸지 않는다. 그 파일들은 §7의 실행 코드 활성화 확인 뒤 별도 asset-guidance에서 함께 전환한다. 부모는 Task allowed 밖 경로도 lane에 배정할 수 있으나 lane끼리 겹칠 수 없고, 열린 lane 소유권과 lane paths 밖 쓰기 금지는 유지한다.

adjacent는 기존 이력·선택적 회귀 검사 자료로 유지한다. 이미 명시한 2a 검사·Task checks·예산 불변·제출 구조·원인 판정은 유지한다. allowed/touches 자동 확대나 과거 결정 소급 생성은 없다. 이미 진행 중인 경로 질문은 기존 답 경로로 마치고 정책 전환 뒤 새 경로 승인 요청을 생성하지 않는다.

검토자는 실제 diff와 결정으로 Goal·Task 목적에 필요한 변경인지 판단한다. 목적 밖 변경·다음 Task 선구현·사용자 결정 변경·검사/보안 규칙 위반은 blocking이다. 계획 경로 밖이라는 사실 자체와 목적 밖 변경을 구별한다.

## 4. 후보 저장과 사용

후보 루트는 `<project>/.theora/agent-assets/<goal>/<task>/a<attempt>/<owner-run>/`다. worktree·run TempDir·attempt 출력과 분리하며 실패·정지 때 지우지 않는다. 소유는 엔진이 정하고 모델 인자로 타 Task·소유자·홈 경로를 고를 수 없다. 같은 attempt의 이어가는 부모 구현 run은 자기 실행 계열 후보를 읽는다. lane 후보는 그 lane 계열만 사용하며 부모/형제는 실행하지 않는다. 부모는 합류 후 목록을 최종 제출에 포함하고 검토자는 전부 읽기 전용으로 본다. 새 attempt는 이전 후보를 자동 사용하지 않고 save 도구로 다시 채택하여 이번 검토에 넣는다.

- `save_skill{role,name,description,body}`: 알려진 역할과 기존 Skill의 이름·한 줄 1–200 rune 설명·1–16,000 rune 본문 형식을 재사용한다. role은 사용 권한을 늘리지 않는다. 계약 스킬이나 내용이 다른 홈 스킬의 같은 이름은 덮지 않고 충돌 오류다.
- `save_tool{name,description,files}`: files는 `{path,content}` 배열인 UTF-8 개발 도구 묶음이다. name/description은 Skill과 같은 문법이다. 경로는 묶음 상대 경로이고 중복·대소문자 별칭·절대 경로·부모 이동·링크·특수 파일·메타데이터 경로를 거부한다. `tool.json`은 엔진 소유 이름·설명·파일/digest 목록이므로 입력으로 덮지 못한다. 바이너리 업로드·설치기·새 Go 모듈은 만들지 않는다.

완성 파일과 정렬한 경로+바이트의 SHA-256을 임시 위치에 쓴 뒤 후보로 공개한다. owner/name 수정은 새 digest를 만들고 과거 검토 대상을 바꾸지 않는다. 실패는 완성 후보로 노출하지 않으며 note에는 엔진이 확인한 소유·종류·이름·digest를 기록한다.

재사용 도구는 동적 function tool/플러그인이 아니라 기존 run으로 실행하는 묶음이다. 목록은 이름·설명·출처다. `read_file`·`list_dir`와 run argv의 정확한 `{tools}/<name>/...` 인자는 해당 run의 후보/공용 목록 안에서만 해석한다. `{assets}/...`는 자기 후보를 읽는 별칭이다. 일반 파일 쓰기로 후보/공용 폴더를 바꾸지 못하고 임의 홈 탐색도 허용하지 않는다. 일회용은 `{tmp}`, 제품 코드만 worktree에 둔다.

save가 진행 중 RequestFrame을 재조립하지 않는다. 작성자는 돌려받은 본문/읽기 별칭으로 새 스킬을 사용하고 다음 run에서 자기 후보가 목록 후보에 합쳐진다. 공용 도구도 run이 원래 있는 역할만 실행하며 검토자·원인 판정에 실행권을 더하지 않는다. 설계 대화의 PC 도구·행동 판정/승인은 바꾸지 않는다.

candidate-use는 `free-commands/free-task-run` 뒤다. G-455의 고정 Git 거부·자격 제거·ref 검사·무출력 제한을 우회하거나 재구현하지 않는다.

## 5. 독립 검토와 완료 후 공용 게시

submit 합류 뒤 후보 이름·소유·파일·digest를 manifest로 고정하고 읽기 전용 스냅샷을 agent-assets 아래에 둔다. capture/review 기록은 candidate commit과 manifest digest를 함께 가진다. 검토 packet은 결정 원문·후보 목록·`{assets}/<snapshot>/...` 읽기 경로를 준다. 내용을 읽지 못한 후보를 PASS로 간주하지 않는다.

PASS와 검토 대화 재사용은 `(candidate_commit,manifest digest)` 쌍에만 적용한다. Git candidate가 같아도 후보가 바뀌면 새 독립 검토를 한다. 기존 코드 gate의 정의는 바꾸지 않는다. 수정/충돌 round·재진입·비교 검토·심판·Goal 최종 검토도 관련 고정 자료를 읽는다. 후보만 있는 제출은 base와 같은 candidate로 검토하지만 후보 없는 기존 빈 제출을 성공시키지 않는다.

done 직전 성공 검토·manifest를 가리키는 게시 요청 note를 남기고 durable done 뒤에만 소비한다. 비교 Task는 현행 ReviewPassed done 의미를 쓰되 같은 검토 일치 조건을 따른다. 비교 스케줄/모델은 바꾸지 않는다. 무수정 Goal 최종 검토 PASS는 이미 게시한 후보를 다시 게시하지 않는다.

엔진의 기존 tick/reset이 미소비 요청을 처리하며 DB transaction 안에서 파일 effect를 실행하지 않는다. 홈은 config.HomeDir에서 구해 agent에 명시 주입한다. 공용 게시 잠금은 기존 codex.LockFile로 프로젝트/프로세스 사이에서 직렬화하고 ctx 취소를 따른다. 잠금 안에서 모델·네트워크나 merge 잠금을 기다리지 않는다.

실제 스냅샷 digest가 검토 manifest와 같을 때만 임시 파일/디렉터리+rename으로 홈의 정해진 위치에 게시한다. 같은 이름/같은 내용은 멱등 성공, 다른 내용은 무덮어쓰기·무자동개명으로 후보와 충돌 결과/WARN을 남긴다. 후보별 결과를 기록해 부분 성공 뒤 중단은 남은 것만 완결한다. I/O 실패는 미소비 요청으로 남겨 다음 tick/reset에서 처리한다. done/main을 되돌리거나 attempt를 재실행하지 않는다. 변조는 성공 처리하지 않고 원인을 남긴다. rename 뒤 결과 note 전에 중단되어도 내용 동일성으로 완결한다.

후보 원본/검토 스냅샷은 이 Goal에서 자동 삭제하지 않는다. worktree/출력 정리가 이 루트를 지우지 않게 한다. 과거 done Task는 manifest/요청이 없으므로 소급 게시하지 않는다. 새 표·worker·재시도 타이머 없이 runs/events를 사용한다.

## 6. 스킬 선택

기존 ContractPath가 고른 역할 계약(arm·프로젝트·기본 출처 우선순위 유지), 해당 역할의 홈 공용 스킬, 해당 작성자만의 후보를 합친다. 같은 이름은 계약 우선이며 후보/홈 이름 충돌은 §4–§5대로 처리한다. 개별 형식 오류는 기존 WARN/생략, 역할 계약 읽기 오류는 기존 시작 실패다. 한 디렉터리 부재가 다른 출처 합치기를 막지 않는다.

RequestFrame 고정 전 선택 콜백이 Task의 기존 judgeInput 작업·범위·최신 지적과 description을 비교한다. Goal 검토는 그 Goal의 검토 작업을 쓴다. Task 없는 설계 대화/부속 역할은 작업을 꾸미지 않고 유효 후보 전부를 노출한다. 기존 Without·권한·계약 조립 순서를 유지한다.

Judge.Nouls·judgeCall·교훈 질문 형식을 재사용하고 purpose는 기존 `lessons`, note의 종류는 skills로 구분한다. 새 DB CHECK/표는 없다. 외부에는 기존 제한의 작업 자료와 description만 보내며 body·도구 소스·결정 원문은 보내지 않는다. 모든 점수의 존재·유한성·0..1을 검사하고 성공 시 p≥0.7을 이름순으로 목록에 넣는다. 비활성·미지원·월 상한·401 중단·실패·불완전/잘못된 점수는 유효 후보 전부를 이름순으로 넣고 사유를 기록한다. 부모 ctx 취소는 실행 취소이며 fail-open으로 덮지 않는다. 20개나 대체 목록 rune 상한은 없다.

선택 이름·설명·본문·출처/digest는 run의 RequestFrame에 고정하고 skill은 그 사본을 읽는다. 새 run은 다시 고른다. 기존 판정 서비스 설정·월 상한·비용 기록을 쓰며 새 가격·기본값을 넣지 않는다.

## 7. 제외와 안전한 계약 전환

advisor·ask_reviewer·wait_answer·입력 주입·escalate 대화·결정 UI·새 관점/attempt 정책·조율자 전체 제거는 후속 항목이다. 토큰/시간/코드 예산 폐지, 예산 파일 삭제, 명령 정책과 운영 설정/자격 변경도 제외한다. 파일 루트·lane 소유권·예산 불변·구조 상한·테스트 보호·gate·독립 검토·엔진 Git 소유는 유지한다.

새 역할·패키지·DB 표·플랫폼 분기·네트워크 서비스·동적 실행 스키마·설치기·자동 자료 삭제·이름 충돌 관리 화면을 만들지 않는다. 개발 보조물은 commit하지 않지만 이 Goal의 Theora 제품 코드/기본 계약은 정상 diff로 commit한다. 재빌드·교체·admission 정책 자체는 바꾸지 않는다.

이번 개정의 checkout은 main이며 `benchmarks/frontier/`가 untracked다. 그 폴더는 읽거나 고치지 않았다. 진행 중 G-455·G-456과 agent/engine/roles/DESIGN이 겹친다. 후보 사용만 실제 선행 Task에 연결하고 다른 Goal을 선구현하지 않는다. 착수 시 실제 base를 읽고 최신 열린 Task spec의 충돌은 독립 설계 검토가 다시 대조한다.

### 7.1 코드 제공과 계약 전환 분리

scope-by-decision은 경로 정책 코드·엔진 생성 알림/packet과 그 코드 동작을 설명하는 DESIGN §3.5·§4.3-2·§7.3/§7.7/§7.8만 바꾼다. 역할 계약, AGENTS.md, REVIEW-PROTOCOL, OPERATOR-BRIEF, IMPLEMENTER-BRIEF는 이 Task의 allowed/touches에서 제외한다. 나머지 기능 Task도 새 도구 사용을 요구하는 계약을 선구현하지 않는다.

asset-guidance는 scope-by-decision과 skill-select에 의존하는 별도 마지막 Task다. 두 직접 선행의 merged_commit은 이 Goal의 필요한 코드 변경을 덮는다. 코드 Task의 done만으로 활성화를 인정하지 않고, 아래 실제 실행 관측을 확인한 뒤에만 경로 승인 제거와 새 도구 안내를 함께 배포한다. 그 전에는 기존 계약·질문/답 경로를 유지하므로 구 실행기의 거절을 해결할 경로가 사라지지 않는다. scope-by-decision을 구현하거나 검토하는 run도 자신의 현재 계약을 먼저 바꾸지 않는다.

### 7.2 실제 실행 코드의 포함 확인

scope-by-decision은 Theora 저장소 Task의 구현/검토 입력에 엔진 소유 `# Engine revision` 관측을 제공한다. 관측은 실제 실행 프로세스의 `BinaryRevision()` 값 R과 현재 Task의 직접 선행별 등록 merged_commit C, 기존 Git.IsAncestor(C,R)의 판정이다. R이 40자 commit으로 확인되고 R/C 객체가 있으며 조상 판정이 성공한 경우에만 `included`다. 미포함은 `not_included`, 값/객체 없음·조회 실패는 `unknown`이며 성공으로 바꾸지 않는다. 외부 프로젝트에는 이 저장소의 binary commit을 억지로 대조하지 않는다.

이것은 모델의 승인 판단이나 새 실행 제어가 아닌 읽기 전용 관측이다. 역할 권한·스케줄·DB schema·재빌드 동작을 바꾸지 않는다. spec 조립 때 현재 프로세스에서 얻어 첫 packet에 넣고, Prior로 이어가는 run에는 현재 RoundMessage에도 넣어 예전 첫 packet의 관측이 현재 실행으로 오인되지 않게 한다. lane Spec이 packet을 다시 만들 때도 실제 자기 run의 동일 실행 관측을 유지한다. 바이너리 파일·.new version·build worktree HEAD·최신 main·도구 존재만으로 R을 대신하지 않는다.

asset-guidance의 구현자가 계약 파일을 편집하기 전에 이 현재 run 관측에서 scope-by-decision과 skill-select의 실제 merged_commit 모두가 `included`인지 확인한다. 이는 일반 agent 도구로 읽을 수 있는 입력 확인이며 별도 사람 브라우저/운영 명령을 요구하지 않는다. 원문 블록과 대조한 R/C를 submit.summary에 넣어 운영자와 독립 검토자가 실행 바이너리 반영을 확인할 수 있게 한다. 누락·not_included·unknown이면 어떤 계약/브리프도 편집하지 않고 기존 ask_user로 실행 바이너리 활성화 필요를 보고한다. 값을 꾸미거나 해당 확인을 착륙 뒤로 미루거나 면제하지 않는다. 재진입 후 편집을 계속하기 전에도 현재 블록으로 다시 확인한다. 새 record/save 도구 노출만으로 경로 정책 활성화를 인정하지 않는다.

`TestRuntimePacket`은 가짜 Git과 고정 실행 revision 입력으로 실제 R 기준 판정, 선행 코드 미포함/객체 부재/조회 오류, 첫 packet과 이어가는 run의 최신 관측을 구별한다. 실행 파일이 바뀌어도 현재 프로세스 R을 최신 소스로 바꾸지 않는 소유 경계는 기존 BinaryRevision을 그대로 쓴다. 이 테스트는 실제 운영 엔진의 활성화 완료를 주장하지 않는다.

### 7.3 같은 정책을 읽는 모든 안내

활성화 확인 뒤 asset-guidance에서 구현자 agent.md/theora.md/tools.md, 검토자 agent.md/tools.md, 원인 판정 agent.md, 조율자 agent.md, 공용 roles/tools.md, AGENTS.md, REVIEW-PROTOCOL §3 및 직접 연관 문장, OPERATOR-BRIEF의 경로 승인 안내, IMPLEMENTER-BRIEF의 붙여 넣는 범위 안내와 DESIGN 장 밖 ask_user 문장을 함께 맞춘다. DESIGN §12.1–§12.4도 같은 Task에서 현재 계약으로 맞춘다. 사람 문서 전체 재작성은 하지 않는다. 결과 변경 등 실제 사용자 결정 질문·검사 실패 처리·엔진 Git 소유는 남긴다.

## 8. Task

줄 수는 production 변경 추정이지 측정치나 상한 증액 요청이 아니다. 아래 각 Task의 touches는 허용 경로에서 `_test.go` 파일을 제외한 나머지 전부이며 카드에는 실제 목록을 펼친다. 공통 규칙: 해당 Goal 절·지정 DESIGN 절과 §3을 읽고, 바꾸는 DESIGN 절은 같은 Task에서 현재 동작/이유로 고친다. 필요한 새 계약만 TESTS.md에 더하고 기존 변형은 계약 표로 검사한다. 전체 검사는 gate가 한다. 임시 루트·가짜 실행기·주입 시계를 쓰고 운영 자료와 외부 네트워크를 쓰지 않는다.

1. **`decision-record` — 구현 결정을 파일에 기록한다** (~290줄) — 읽기: Goal §2, DESIGN §3·§5(events)·§7.3·§7.7·§12.2. 부족한 것: 1·4·5. 비종료 도구·실제 작성자·중복 방지·Markdown/reset·검토 연결을 구현한다. 완료 조건: 새 TestDecisionRecord(agent/engine/store의 각 경계)는 기록 후 다음 모델 턴과 submit, 부모/두 lane의 실제 소유, 중복 호출과 파일 게시 전 중단/reset의 단일 D 기록, 파일/검토 원문 일치, 빈 칸/잘못된 경로/저장 실패를 검사한다. 허용 경로: core/agent/decision.go, core/agent/types.go, core/agent/schema.go, core/agent/maestro.go, core/agent/packet.go, core/agent/contract_decision_record_test.go, core/engine/decisions.go, core/engine/stages.go, core/engine/lanes.go, core/engine/reset.go, core/engine/contract_decision_record_test.go, core/store/decisions.go, core/store/decisions_test.go, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: 이 목록의 테스트 외 파일. deps: 없음. checks: [["go","test","./core/agent","./core/engine","./core/store","-count=1"]].

   brief — 이유: 판단을 종료 질문으로만 남기지 않는다. 바꿀 것: 비종료 결정·프로젝트 파일·검토 원문. 방식: 기존 runs/events와 엔진 파일 게시.

2. **`scope-by-decision` — 경로 판단 코드와 실행 관측을 바꾼다** (~280줄, 삭제 포함) — 읽기: Goal §2–§3·§7, DESIGN §3·§4.3-2·§7.3·§7.7·§7.8·§12.1–§12.4·§15.4. 부족한 것: 2·4·9·10의 코드. 쓰기/submit/delegate/검토 packet의 승인 가정만 바꾸고 역할 계약·하네스·사람 문서는 편집하지 않는다. 예산 불변·lane 소유·원인 판정·선택적 2a 검사는 유지한다. Theora Task 입력에 실제 BinaryRevision과 직접 선행 merged_commit 포함 여부를 관측으로 제공한다. 완료 조건: TestSubmitScope의 옛 거절 기대를 명시 변경하고 TestLanes·TestDirectionNotices·TestPacket·TestSubmitContract의 해당 표로 allowed 밖 변경이 gate/검토 입력에 도달하고 새 lane 경로는 기록되며 lane 침범은 거부됨을 검사한다. 새 TestRuntimePacket은 실제 실행 R 기준 포함/미포함/unknown, 조회 실패와 재진입 최신 관측을 검사한다. 허용 경로: core/agent/rules.go, core/agent/packet.go, core/agent/finish.go, core/agent/contract_direction_notices_test.go, core/agent/contract_packet_test.go, core/agent/contract_submit_contract_test.go, core/engine/submit_scope.go, core/engine/lanes.go, core/engine/stages.go, core/engine/runtime_packet.go, core/engine/contract_runtime_packet_test.go, core/engine/contract_submit_scope_test.go, core/engine/contract_submit_scope_contract_test.go, core/engine/contract_submit_scope_boundary_test.go, core/engine/contract_lanes_test.go, docs/core/design/03-budgets.md, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/TESTS.md. touches: 이 목록의 테스트 외 파일. deps: decision-record. checks: [["go","test","./core/agent","./core/engine","./core/store","-count=1"]]. DESIGN 변경은 §3.5·§4.3-2·§7.3/§7.7/§7.8의 코드 동작/관측에 한정한다. 계약 전환은 asset-guidance가 맡는다.

   brief — 이유: 계약을 먼저 바꾸면 구 실행기의 거절 경로가 사라진다. 바꿀 것: 범위 판단 코드와 실제 실행 포함 관측. 방식: 기존 submit tree·packet·BinaryRevision·Git.IsAncestor를 쓰고 계약은 유지한다.

3. **`candidate-save` — 개발 도구·스킬을 후보로 저장한다** (~280줄) — 읽기: Goal §4, DESIGN §3·§7.3·§12.1·§13.1. 부족한 것: 3·4. save_skill/save_tool의 소유 연결·완성 후보·digest·충돌·입력 검증을 구현하고 홈에는 게시하지 않는다. 완료 조건: 새 TestCandidateAssets는 실제 임시 파일의 바이트/digest, 실패 입력의 무부분게시, 부모/lane/타 Task 소유 분리를 검사하고 TestRoleTools의 비구현자/Without 경계를 유지한다. 허용 경로: core/agent/assets.go, core/agent/types.go, core/agent/schema.go, core/agent/maestro.go, core/agent/skills.go, core/agent/contract_candidate_assets_test.go, core/agent/contract_role_tools_test.go, core/engine/asset_candidates.go, core/engine/stages.go, core/engine/lanes.go, core/engine/contract_candidate_assets_test.go, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/TESTS.md. touches: 이 목록의 테스트 외 파일. deps: 없음. checks: [["go","test","./core/agent","./core/engine","./core/store","-count=1"]].

   brief — 이유: 개발 보조물을 제품 diff나 홈에 바로 쓰면 안 된다. 바꿀 것: 작성자 소유 완성 후보. 방식: 엔진 경로 주입·agent 검증·기존 Skill 형식.

4. **`candidate-use` — 자기 후보와 공용 도구를 읽어 쓴다** (~220줄) — 읽기: Goal §4, DESIGN §3·§7.2–§7.3·§12.1·§13.1. 부족한 것: 3·4·9. 제한된 {assets}/{tools} 읽기·목록·argv 해석을 구현하고 쓰기 루트/run 권한/Git 보호를 넓히지 않는다. 완료 조건: 새 TestAssetAccess는 가짜 명령 실행기의 실제 전달 argv, 같은 attempt 작성자 접근, 중단 후 접근, 공용 읽기, 다른 lane/Task·없는 후보·부모 이동·링크·검토자 실행/쓰기 거부를 검사한다. 실제 링크는 기존 boundary_test.go에서만 검사한다. 허용 경로: core/agent/asset_paths.go, core/agent/types.go, core/agent/tools.go, core/agent/paths.go, core/agent/contract_asset_access_test.go, core/agent/boundary_test.go, core/engine/asset_candidates.go, core/engine/compare.go, core/engine/lanes.go, core/engine/contract_asset_access_test.go, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/TESTS.md. touches: 이 목록의 테스트 외 파일. deps: candidate-save, free-commands/free-task-run. checks: [["go","test","./core/agent","./core/engine","./core/store","-count=1"]]. G-455의 실제 base 구현을 읽어 명령 보호를 보존한다.

   brief — 이유: 후보 사용과 작성자 격리가 함께 필요하다. 바꿀 것: 자기 후보·공용 도구의 제한된 읽기/실행. 방식: 기존 파일/명령 실행기와 엔진 목록 별칭.

5. **`asset-review` — 후보 내용을 고정해 독립 검토에 넣는다** (~290줄) — 읽기: Goal §2·§5, DESIGN §3·§4.3-3–§4.3-5·§4.7–§4.9·§7.7·§12.3. 부족한 것: 5·6. 후보 manifest/snapshot·결정 원문을 검토에 붙이고 candidate+manifest로 PASS/대화 재사용을 제한한다. 후보만 있는 제출과 Goal/비교 검토·심판에도 해당 자료를 연결한다. 완료 조건: 새 TestAssetReview는 diff 밖 원문 열람, 같은 candidate에서 후보 변경의 새 검토, 재시작/합류 lane/후보만 있는 제출의 올바른 manifest·결정을 검사한다. 허용 경로: core/agent/packet.go, core/agent/asset_paths.go, core/agent/contract_packet_test.go, core/engine/asset_review.go, core/engine/attempt.go, core/engine/stages.go, core/engine/round_stages.go, core/engine/restart_stages.go, core/engine/goal_review.go, core/engine/grade.go, core/engine/contract_asset_review_test.go, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/REVIEW-PROTOCOL.md, docs/core/TESTS.md. touches: 이 목록의 테스트 외 파일. deps: candidate-use, decision-record. checks: [["go","test","./core/agent","./core/engine","./core/store","-count=1"]]. REVIEW-PROTOCOL은 후보 검토 입력만 맞추며 경로 승인 문장은 asset-guidance 전까지 유지한다.

   brief — 이유: Git diff 밖 후보도 독립 검토 대상이다. 바꿀 것: 검토 바이트와 완료 대상 일치. 방식: capture/review의 candidate와 고정 manifest 결합.

6. **`asset-publish` — 완료된 후보만 홈 공용으로 게시한다** (~290줄) — 읽기: Goal §5, DESIGN §3·§4.3-6–§4.3-7·§4.6–§4.7·§5(events)·§12.1·§13.1. 부족한 것: 6. done 전 요청·done 뒤 게시/결과·tick/reset 완결·홈 잠금/digest 확인을 구현한다. 완료 조건: 새 TestAssetPublication은 PASS 전/실패/정지 격리, durable done 뒤 동일 바이트, done 직후/rename 뒤 기록 전 중단, 두 프로젝트 이름 충돌, 부분 성공/I/O 실패/변조와 비교 done의 대상을 임시 홈에서 검사한다. 허용 경로: core/engine/asset_publish.go, core/engine/asset_review.go, core/engine/scheduler.go, core/engine/reset.go, core/engine/attempt.go, core/engine/contract_asset_publication_test.go, core/store/asset_requests.go, core/store/asset_requests_test.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/TESTS.md. touches: 이 목록의 테스트 외 파일. deps: asset-review. checks: [["go","test","./core/agent","./core/engine","./core/store","-count=1"]]. 새 표/worker/타이머 없이 처리하며 done 취소·재병합은 하지 않는다.

   brief — 이유: 검토 전 유출과 완료 직후 공유 유실을 막는다. 바꿀 것: 검토한 완료 후보의 공용 게시. 방식: 기존 done/events·홈 잠금·완성 rename.

7. **`skill-select` — 계약·공용 스킬을 관련성으로 고른다** (~290줄) — 읽기: Goal §6, DESIGN §3·§7.2·§7.7·§12.1·§12.7·§12.9·§13.4. 부족한 것: 7·8. 계약+홈+소유 후보 병합과 고정 전 선택으로 바꾸고 lessons 목적/비용 경계를 재사용한다. 완료 조건: TestSkillLoading의 20개 절단 기대를 명시 변경해 21번째 목록/본문을 검사한다. 새 TestSkillSelection은 계약 우선, .7 경계, 잘못된 점수/꺼짐/실패·Task 없는 run의 전체 노출, ctx 취소와 run 내 본문 고정을 검사한다. 허용 경로: core/agent/skills.go, core/agent/types.go, core/agent/loop.go, core/agent/contract_skill_loading_test.go, core/agent/contract_role_tools_test.go, core/engine/skill_select.go, core/engine/compare.go, core/engine/lanes.go, core/engine/contract_skill_selection_test.go, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/TESTS.md. touches: 이 목록의 테스트 외 파일. deps: asset-publish. checks: [["go","test","./core/agent","./core/engine","./core/store","-count=1"]]. 본문/소스/결정 원문 외부 전송과 대체 목록 상한은 금지한다.

   brief — 이유: 이름순 절단으로 필요한 공용 지식이 빠진다. 바꿀 것: 계약 우선 관련 목록과 실패 시 전체 후보. 방식: 기존 Skill 파서·RequestFrame·Judge 경계.

8. **`asset-guidance` — 활성 코드에 맞춰 경로·후보 계약을 전환한다** (production 코드 추가 없음) — 읽기: Goal §2–§7, DESIGN §3·§7.3·§7.7·§12.1–§12.4·§15.4. 부족한 것: 1·2·3·7의 안내, 10·11. 편집 전 현재 run의 Engine revision에서 scope-by-decision과 skill-select의 실제 merged_commit 모두 included인지 확인하고 원문 R/C를 제출한다. 누락/미포함/unknown이면 어떤 계약/브리프도 편집하지 않고 기존 ask_user로 활성화 필요를 보고한다. 확인 뒤 구현자·검토자·원인 판정·조율자·하네스·검토 절차·두 사람 브리프의 경로 승인 가정과 새 도구 사용 안내를 함께 전환한다. IMPLEMENTER-BRIEF는 붙여 넣는 범위 안내와 경로 밖 DESIGN 장 질문 문장만 맞춘다. 완료 조건: 기존 TestRoleFiles·TestRoleInstructions의 조립/길이를 유지하고 독립 검토자가 현재 실행 포함 원문, 실제 스키마, 모든 소비 경로의 문장을 대조한다. 활성화는 선행 done/도구 존재로 대체하지 않으며 글자 부재 확인용 새 테스트는 만들지 않는다. 허용 경로: roles/implementer/agent.md, roles/implementer/theora.md, roles/implementer/tools.md, roles/reviewer/agent.md, roles/reviewer/tools.md, roles/cause/agent.md, roles/maestro/agent.md, roles/tools.md, AGENTS.md, core/agent/contract_role_files_test.go, core/agent/contract_role_instructions_test.go, docs/core/design/12-roles.md, docs/core/REVIEW-PROTOCOL.md, docs/core/OPERATOR-BRIEF.md, docs/core/IMPLEMENTER-BRIEF.md. touches: 이 목록의 테스트 외 파일. deps: scope-by-decision, skill-select. checks: [["go","test","./core/agent","./core/engine","./core/store","-count=1"]]. DESIGN §12.1–§12.4를 같은 Task에서 현재 계약으로 맞추고 사용자 소유 결정·기존 Git/검사 경계는 유지한다.

   brief — 이유: 구 실행기와 새 계약의 충돌 및 같은 원인의 외부 안내를 함께 막는다. 바꿀 것: 활성화 확인 뒤 일관된 경로·후보 계약. 방식: 현재 run의 실행 revision 포함 관측을 확인하고 모든 직접 소비 문장을 함께 전환한다.

등록 때 엔진이 마지막 goal-review를 붙이며 카드에 직접 넣지 않는다.