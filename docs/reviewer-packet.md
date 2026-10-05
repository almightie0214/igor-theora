# 독립 Reviewer packet과 Studio admission

이 문서는 Studio의 [`AdmitReviewer`](../internal/studio/reviewer.go) 소비 경계와 실제 권한 보장을 설명한다. 독립성의 정본은 [독립 Reviewer](agents-and-runtime.md#독립-reviewer)다. Provider dispatch, verdict 수락, Fix 배정, publish와 Task 완료는 이 API의 책임이 아니다.

## 입력과 봉인

신뢰된 Flow/Crew composition은 `ReviewerCommand`에 인증된 Review `NodeRunRequest`, Reviewer `CrewMaterial`, budget, Task 명세·acceptance, 승인 repository, `CandidateReference`, `StructuralGateReference`, 별도 scratch를 전달한다. Agent Tool에 이 API를 노출하지 않는다. Caller는 명세를 Task 정본에서 가져오며 임의 대화로 대체하지 않는다.

`AdmitReviewer`는 다음을 직접 해석한 `ReviewerPacket`을 기존 `RunManifest.Admission.Review`에 원자적으로 봉인한다.

- C의 commit/tree/base와 private Lane 없는 implementation provenance
- 고정 H, M commit/tree: diff와 regular Git blob은 이 object에서 필요할 때 조회
- exact candidate에 연결된 gate reference, outcome·exit, policy digest와 soft warning
- 원 Implementation 제출의 `summary`와 선택적 `claims[]`/`unverified[]`, source Agent/NodeRun,
  submission digest, 실제 source/revision/range와 현재 candidate binding을 가진 bounded Handoff
- Reviewer Role Contract와 실제 execution guarantee

Gate의 불완전 실행·operational failure·변조·다른 candidate/tree binding은 거부한다. Hard violation은 그대로 Review evidence에 남기며 pass나 Task 성공으로 변환하지 않는다. Packet이 manifest 저장 한도를 넘으면 잘라서 성공시키지 않고 실패한다.

Handoff는 별도 보고서나 새 lifecycle이 아니다. Studio가 이미 봉인한 ImplementationSubmission에서
읽고 `ImplementationArtifact.Provenance.SourceAgentRun`과 candidate의 head/commit/tree에 다시
결속한다. 모델이 낸 evidence reference는 source Run의 owner receipt로 확인한다. Project-readable
source는 exact source/revision/range/digest로 연결하고, 실행·검사 receipt처럼 직접 열 수 없는 기존
owner evidence는 reference·kind·digest만 전달해 reference 존재를 claim 입증으로 승격하지 않는다.

Reviewer admission 때 철회·교체된 source를 다시 검사해 해당 claim 묶음을 제외하고 `partial`,
`omitted_claims`와 같은 제출의 `unverified`를 보존한다. 이 검사는 새 manifest 저장 transaction에서
한 번 더 수행해 read와 admission 사이의 권한 변경을 거부한다. `source.read`가 없는 Reviewer에게만
검증한 bounded source 본문을 packet에 직접 넣고, Tool이 있으면 locator를 재사용한다. 이미 봉인한
같은 admission의 replay는 mutable source를 다시 열지 않고 원 manifest bytes를 반환한다. 전달
projection digest와 실제 delivered digest는 구분한다. Handoff 부재나 빈 claims는 정상이며 기존
summary와 exact candidate 검토를 막지 않는다.

`Request`의 graph body, input payload, checkpoint, remaining work를 복사하지 않는다. Run identity별 별도 Room/Lane을 만들어 Implementer/resolver Room의 private/shared journal을 모두 제외한다. 같은 Run의 동일 재전송은 기존 manifest를 반환하며, 명세·후보·gate·권한 변경은 충돌이다. 중간 중단은 빈 Room/Lane을 남길 수 있지만 부분 packet을 dispatchable Run으로 만들지 않는다. `Manifest(ctx, lane, run)`은 저장한 exact packet을 재열람한다.

## 권한과 실행 보장

Crew의 Reviewer role·contract와 read/diff/review 제출 allowlist를 확인한다. Studio가 실제 제공하는 `workspace.read`는 mutable checkout이 아니라 manifest의 고정 tree에서 blob을 읽는다. Literal path만 허용하고 `.git`, traversal, symlink, gitlink, 없는 source를 거부한다. 큰 파일은 명시 `Offset`/`Limit`으로 읽으며 reopen 수단 없이 tail을 잘라 성공시키지 않는다.

Reviewer broker는 source/scratch write와 Agent process를 거부한다. Scratch는 현재 candidate, Git common storage와 실제로 존재하는 sibling worktree 어느 것과도 겹칠 수 없다. 현재 candidate 디렉터리는 직접 확인하며, 해당 경로 유실과 권한·읽기 오류는 계속 거부한다. 무관한 과거 worktree 등록의 경로가 없어도 고정 candidate object와 현재 검토 공간이 유효하면 리뷰를 허용한다. 누락 등록은 진단 로그와 별도 Git 정리 대상으로 남기며 admission이 등록·잠금·index를 수정하지 않는다. 누락 경로라도 scratch와 겹치거나 경로 확인 오류가 단순 부재가 아니면 실패 폐쇄한다. 과거 등록의 전체 정합성을 리뷰 전제조건으로 두는 대신 현재 검토의 실제 충돌을 차단하는 계약이다. 저장소 아래에서는 host가 예약한 `.theora/scratch/<task-or-run>`만 허용하며 다른 source 하위 경로는 거부한다. Scratch는 host evidence용이며 Reviewer write grant가 아니다. Process profile과 approval을 상속하지 않는다. 보장은 broker의 read-only 정책이지 OS sandbox가 아니며 신뢰된 host/operator의 파일 변경을 막는다는 주장을 하지 않는다. Git 읽기는 Studio 내부 object reader이고 candidate 프로그램을 실행하지 않는다.

Protected context는 작은 packet binding을 user evidence로 전달하고 Crew authority와 분리한다. Diff·Sources와 gate stdout/stderr는 packet에 복사하거나 매 요청에 선주입하지 않는다. Git object와 기존 gate artifact·process receipt가 정본이며 Tool의 byte 범위로 읽는다. Tool 결과의 기존 UTF-8/base64 projection은 유지한다. 새 candidate의 검토는 새 Reviewer 문맥에서 시작한다. 같은 packet의 인증된 continuation은 해당 Reviewer의 Lane·checkpoint·완료 Tool 이력과 누적 예산을 이어받으며, 구현자나 다른 Reviewer의 문맥을 가져오지 않는다. Provider routing·capacity·budget·cancel·unknown-effect 정산은 기존 Studio 경계를 사용해야 한다.

지원 불가로 확정·정산된 모델 경로는 정식 Task 실행 요청 뒤 동일 Agent·Role 계약·Tool 권한의 승인된 경로로만 교정할 수 있다. 원 admission과 exact candidate·Gate·packet은 변경하지 않고 새 Run에 봉인한다. 단순 설정 변경이나 다른 중단 원인은 route 변경 허가가 아니며, 미정산 usage/effect는 기존 재개 fence를 유지한다.

Flow는 해당 Review의 통합 예약이 해제되지 않았고 현재 branch·round의 소유권이 유지될 때만 이 경로 교정을 같은 Review Node에서 허용한다. 예약이 해제됐거나 다른 통합 단계가 중단된 경우에는 같은 semantic round의 fresh operational attempt가 필요하다. 모델 경로 변경만으로 새 Prepare·Gate를 반복할 필요는 없지만, 게시 전 target head 검증과 변경 시 새 검토 의무는 그대로 유지한다.

Native `workspace.read`는 `path`와 선택적인 `offset`/`limit` 쌍을 받는다. `workspace.diff`는 `path`, `offset`, `limit`을 받아 고정 H와 M을 Git으로 비교한다. 빈 path는 전체 diff, 나머지는 literal path다. 임의 ref·명령 옵션은 받지 않는다. 범위는 byte 단위이며 limit은 1–32768이다.

`source.read`는 같은 Run의 settled Tool call ID를 다시 열 수 있다. `gate:stdout`과 `gate:stderr`는 봉인한 gate reference의 checker 출력을 연다. `implementation:processes`는 exact implementation 제출에 연결된 SourceAgentRun의 process call/invocation/status 목록을 반환한다. 개별 출력은 목록의 `OriginRun`을 `origin_run`, `Call`을 `source`로 넣어 읽는다. 모두 `offset`/`limit`으로 나눠 읽으며, unrelated Run과 implementation의 file Tool/private context, 미정산 process 출력은 거부한다. Process 결과는 기존 `processToolResult`의 exit/stdout/stderr/truncated/error만 반환하고 environment·approval·credential binding은 내보내지 않는다.

이 목록은 실행 당시 tree나 전체 명령 인자를 보증하지 않는다. 기존 process receipt에는 tested tree가 없으므로 implementation과의 연결을 최종 candidate 검증으로 승격하지 않는다. 필수 검증과의 대응이 입증되지 않으면 Reviewer는 그 한계를 summary에 남기고 확인 가능한 diff·관련 코드·테스트 코드 검토를 끝낸다. 자료 한계만으로 공통 stop이나 새 필수 증거 형식을 요구하지 않으며, 구체적인 수용 조건 불충족은 근거 있는 finding으로 판단한다. 테스트 실행은 Implementer/Gate, 운영 확인은 배포 후 해당 owner의 역할이다. 미배포 후보의 운영 UI/API 증거나 매 검토의 운영 실험을 요구하지 않는다. 검토 범위·후속 round·중단 조건과 출력은 [Reviewer 역할 계약](../roles/reviewer/agent.md)을 따른다. Structured verdict 수락은 별도의 [Flow acceptance 경계](review-verdict-acceptance.md)다.

### 선택 근거

Packet에 diff·source·대량 구조 보고서를 복제하면 저장·provider encoding·재열람 경로가 중복되고, 실제 실행 receipt 접근 문제도 해결하지 못한다. 고정 Git object와 기존 owner receipt를 필요할 때 읽는 경로로 통합한다. 새 evidence table/publisher는 두지 않으며 candidate 고정, read-only 권한, Gate operational/unknown 보호와 최종 게시 검증은 유지한다.


## 소비와 검증 경계

신뢰된 caller는 `AdmitReviewer`의 반환값에서 `manifest.ID`와 `manifest.Admission.Lane`을 소비한다. 기존 Studio context·Tool·process 경계는 저장된 `Admission.Review`로 이 Run의 정책을 적용한다. 일반 `Admit`에 임의 packet을 주입할 수 없으며, 이 API만으로 Bridge scheduler에 Review dispatch를 등록하거나 Flow verdict를 수락하지 않는다. 후속 composition은 인증된 claim에서 이 command를 구성하고 반환한 독립 Lane/Run을 executor에 전달해야 한다.

`go test ./internal/studio -run TestReviewer -count=1`은 실제 Git candidate와 fresh checker를 사용하는 Windows/amd64 검증이다. Packet의 읽을 수 있는 모델 입력, private context 제외, replay/reopen, host source 변경 뒤 exact object 읽기, native Tool의 큰 source 재열람, 쓰기/process 거부와 잘못된 gate·source·scratch를 검사한다. Checker 실행을 보장하지 않는 플랫폼에서는 관련 fixture를 skip하며 native 실행 PASS로 간주하지 않는다. 정확한 검증·독립 리뷰·통합 근거는 해당 PR에 기록한다.
