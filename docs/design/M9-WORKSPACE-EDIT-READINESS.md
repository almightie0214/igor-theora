# M9 모델 작업 도구와 파일 I/O 보완

M9-T01 준비 점검(#103)의 기준 `853aaefb3e25c16e262d293de23369ac10fc08db`에서 선정한 A/B/C/D는 기존 UI source와 test 파일을 수정해야 한다. 현재 `workspace.write`는 create-only이며 production native model loop에 기존 파일 patch와 범용 process 실행이 연결되지 않았다. 운영 host/object staging 보완(PR183, PR184)과 별개의 제품 source 누락이다.

2026-09-10 사용자는 T09를 중지하고 네 harness의 파일 CRUD를 비교한 뒤 **범용 process + 일괄 patch + 내부 SHA/캐시 관리**를 선택했다. 관련 설계를 수정한 뒤 T09를 진행하도록 명시했다. 이 문서가 T09의 현재 계약이며 원 PR186의 process 제외·모델의 전체 파일 열람을 편집 선행 조건으로 요구하는 내용은 대체한다. 원 attempt, stopped receipt와 salvage는 보존하고 새 계약에 맞는 의도만 재사용한다.

## 실행 순서와 종료 경계

기존 큐 **M11-T09 → 미완료 M9-T01..T05**를 유지한다. T09는 `{solo}`이며 선행은 완료된 T08과 T01 준비 진단이다. T01 완료를 선행으로 요구하지 않는다. AR은 T09까지만 실행하고 coordinator가 독립 검토·focused 회귀·fresh 구조 gate·reviewed tree·non-force 통합·exact target ref를 대조한다. 다음 준비와 실제 live 입력은 그 뒤 현재 source에 맞춰 확정한다. T09 완료는 T01 준비·live 승인·B7 완료가 아니며 M9-T05 이후 미등록 작업은 시작하지 않는다. 이후 사용자 중지/취소가 우선한다.

### M11-T09

**Studio의 범용 process·일괄 patch와 효율적인 파일 관측** `{solo}`

대응 Issue: [#185](https://github.com/almightie0214/igor-theora/issues/185).

목표는 모델이 작업 방법을 선택할 수 있는 기본 수단을 제공하면서 하네스가 요구하는 불필요한 read/edit 왕복을 줄이는 것이다. 특정 리팩터링·설정 변경 등 기능별 Tool을 만들지 않는다. 모델이 스스로 요청한 모든 재읽기를 제거하거나 측정 없이 토큰 절감률을 약속하지 않는다.

#### Owner와 구현 경계

- Studio는 Tool 실행·workspace 관측·process lifecycle 및 durable receipt를 소유한다. Crew는 immutable Tool authority, Flow는 개발 Graph/예약/통합 정본을 유지한다. Bridge는 기존 production admission/executor를 연결한다. 다른 owner table을 직접 쓰거나 별도 scheduler·공용 manager를 만들지 않는다.
- 책임별로 (1) workspace 관측/patch, (2) 기존 process executor의 native model 연결, (3) Bridge Implement/Fix composition과 acceptance를 구현한다. 새 Tool wire·직접 dispatch·현재 Crew 설정·문서/fixture를 함께 맞추며 복수 내부 계약·migration을 추가하지 않는다.
- 기존 `tool_workspace.go`, `tools.go`, `native_loop_protocol.go`, `process.go` 및 process profile/approval/effect executor, `development_model.go`와 session binding을 먼저 읽는다. 기존 실행 owner를 재사용하고 이름만 같은 두 번째 process runner를 만들지 않는다.

#### 모델 작업 수단

- 범용 process Tool은 모델이 지정한 executable/argv로 검색, 파일 생성·수정·삭제, build/test와 프로젝트 script를 수행한다. Shell은 명시적인 shell executable/arguments로 실행한다. 기능별 허용 명령 wrapper 목록으로 작업 방법을 제한하지 않는다. CWD·scratch·환경·output·timeout은 기존 승인된 execution scope와 명시 budget을 따른다.
- 기존 ProcessApproval, 지원 platform/profile, 현재 operator authority, Crew allowlist, secret 비상속 및 cancel/Wait/drain/unknown 정산 경계를 통해 실제 native model loop에 연결한다. 승인된 scope 안의 모델 선택 명령마다 새로운 사용자 승인이나 read 의식을 요구하지 않는다. 필요한 정상 owner approval/binding은 production session과 Implement/Fix admission에도 연결하며 fixture 전용 활성화로 완료하지 않는다.
- Process 지원은 trusted-local의 실제 보장 수준으로 표현한다. 일반 process의 간접 파일 접근을 patch path guard로 격리했다고 주장하지 않는다. 모델 요청·fixture·이번 개발 지시로 실제 운영 receipt를 합성하지 않는다. Reviewer는 read-only이고 process/patch 권한을 받지 않는다. Git 통합·게시와 runtime 정본 write는 기존 owner 전용이다.
- 범용 patch는 한 호출에 여러 파일 및 파일별 여러 hunk의 생성·수정·삭제를 표현한다. 모델이 patch와 process 중 적절한 수단을 선택할 수 있다. 기존 파일 전체 내용을 다시 제출하거나 전체를 읽었다는 증명을 patch 선행으로 요구하지 않는다. Hunk와 필요한 문맥의 실제 일치를 검증하며 애매하거나 틀린 patch는 근거를 반환한다.
- `workspace.patch`의 공개 JSON schema와 wire 검증은 연산별 필드를 동일하게 제한한다. `create`는 `path`, `operation`, `content`만, `update`는 `path`, `operation`, 비어 있지 않은 `hunks`만, `delete`는 `path`, `operation`만 받는다. Hunk는 비어 있지 않은 `old`와 명시적인 `new`를 요구한다. 빈 `content`와 빈 `new`는 허용하지만 누락·null 또는 다른 연산의 필드는 빈 값이어도 허용하지 않는다. 경로 안전성·중복 경로·byte 제한·실제 hunk 일치는 실행 검증에서 별도로 확인한다.
- 새 파일 생성·전체 쓰기 등 기존 유효한 기본 연산은 필요에 따라 같은 현행 Tool 계약 안에서 유지하되 create-only 옛 경로를 위한 compatibility 분기를 추가하지 않는다. 결과·byte 제한은 명시하고 숨은 작은 step cap을 만들지 않는다.

#### SHA와 캐시 — 하네스 내부의 파일 상태

- 파일 SHA-256은 내용 동일성을 확인할 뿐 모델이 전체를 읽었거나 기억한다는 증거가 아니다. Workspace identity·정규화한 경로·내용 digest·보유 byte 구간을 내부 관측으로 관리한다. SHA 계산·비교와 자기 수정 뒤 갱신을 모델에게 수행시키지 않는다.
- 성공한 patch의 적용 결과로 보유 내용과 digest를 갱신한다. 이를 확인하려고 모델 read를 강제하지 않는다. 하네스 내부 검증 때문에 전체 파일을 모델에 다시 보내거나 같은 diff를 반복 출력하지 않는다.
- SHA는 모델 입력에서 필수가 아니다. 매번 '변경 없음', '이미 읽었으니 읽지 말라' 등의 안내, 별도 system/user 메시지나 context annotation을 넣지 않는다. 짧은 read 참조를 구현상 사용하더라도 쓰기 권한·전체 열람 증명으로 취급하지 않는다.
- 모델이 명시적으로 read를 요청하면 요청한 내용/범위를 반환한다. 내용이 같다는 이유로 빈 결과나 unchanged 안내로 대신하지 않는다. 내부 캐시가 유효하면 재사용하며 output truncation과 읽은 범위는 정확히 표현한다. 문맥 압축 뒤 필요한 재조회도 허용한다.
- 범용 process는 파일을 바꿀 수 있으므로 기존 관측을 무효화하고 후속 필요 시 실제 파일로 재검증한다. SHA 계산은 파일 byte를 읽어야 하며 디스크 I/O 자체가 사라진다고 주장하지 않는다. mtime/size만 같다고 SHA 동일성을 단정하지 않는다. 영구 캐시 DB, 별도 watcher 및 repository 전체 재해시는 필수로 만들지 않는다.

#### 독립 worktree·실패·통합

- 현재 실행 전제는 Task별 독립 worktree와 단일 실행 주체다. 같은 workspace에서 관리하는 process 완료/정산과 다음 patch의 순서를 지킨다. 선임·후임의 공유 파일 동시 편집 조정은 미래 sub-agent 구현에서 다루고 T09에 일반적인 다중 writer/lock manager를 추가하지 않는다.
- Task 간 후보 충돌은 기존 Prepare/3-way merge와 conflict 복구 경로가 처리한다. 파일 Tool에 새로운 자동 병합 체계를 넣지 않는다. 관측과 다르거나 patch가 맞지 않으면 관련 실패 위치·필요한 변경 구간만 반환하고 모델이 필요한 부분을 검색/read하여 조정한다.
- Patch 자체의 path traversal, `.git`, symlink/reparse 및 외부 hardlink inode 덮어쓰기 방어는 유지한다. 독립 worktree라는 실행 가정과 적대적 외부 writer에 대한 OS 격리 보장은 구분한다. 임시 파일 교체를 무조건적인 비교 후 원자 쓰기로 표현하지 않는다.
- 여러 파일 patch는 전체 입력의 구문·경로·hunk를 effect 전에 검증한다. 이후 I/O 실패가 발생하면 실제 적용/미적용/불명확 파일을 구분해 반환한다. 다중 파일 전체 원자성을 주장하거나 실패를 전체 rollback 성공으로 표시하지 않는다. 재시도 시 적용된 hunk를 blind replay하지 않는다.
- 기존 durable intent, 같은 call ID/payload replay, payload 충돌, crash/reopen과 effect unknown 보존을 유지한다. 확정된 무효과 거부는 정상 Tool 실패이며 불명확 effect는 성공/무효과로 바꾸지 않는다. 캐시는 폐기 가능한 파생값이고 journal/receipt를 대신하지 않는다.

#### 완료 검증

- 먼저 현재 create-only/미노출 process 때문에 실패하는 focused 회귀를 고정한다. Patch의 multi-hunk/multi-file create/update/delete, 부분 read 후 편집, 자기 연속 수정, stale/invalid hunk, path/link 방어, 일부 I/O 실패와 replay/unknown을 검증한다. Windows symlink 권한 부족은 해당 검증만 SKIP으로 명시한다.
- 정상 Crew·operator approval/실행 profile과 기존 process owner를 통해 native model 요청이 실제 process CRUD에 도달함을 검증한다. 미승인·취소·만료·Reviewer 직접 호출 거부, cancel/timeout/Wait/drain, 같은 call 재전송과 unknown 보존을 변경 영향 범위에서 확인한다. Routine command마다 승인 요청을 추가하지 않는다.
- production native model loop와 Bridge Implement/Fix에 local HTTP model 및 임시 Git을 연결한다. 이미 추적 중인 파일의 여러 변경을 하나의 patch로 만들고, 별도 process 작업이 관측을 바꾼 뒤 필요한 구간을 다시 읽어 작업을 계속한다. findings→Fix 결과가 immutable candidate·기존 3-way 준비·검토·exact local publication까지 도달해야 한다. 외부 fixture code가 모델 대신 변경하거나 prebuilt success/직접 SQL seed로 통과시키지 않는다.
- 효율 회귀는 내부 SHA 계산/비교가 추가 model call이나 안내 메시지를 만들지 않음, 자기 patch 뒤 확인 read가 필수 아님, 여러 hunk를 한 호출로 처리함, 명시 read 결과가 생략되지 않음을 실제 request/result transcript로 확인한다. 해당 시나리오의 Tool 호출 수·모델로 전달한 byte/token(가용한 계량)을 기록하고 근거 없는 절감률·실사용 성능을 주장하지 않는다.
- 기존 T08 UI/병렬 refill·선행 source 검증을 재사용한다. 신규 LSP·embedding 검색, sub-agent 공유 workspace 조정, M9 UI 목표 구현과 별도 자동 병합은 제외한다. Source 변경에 맞는 현재 Tool/개발 세션 문서를 갱신한다.
- Production Go file 400 권장/600 hard, 함수 60 권장/100 hard, complexity 15, nesting 4를 지킨다. 독립 Reviewer와 fresh 구조 checker build/직접 실행의 canonical stdout/stderr, exact reviewed tree, non-force 통합·target-ref 확인을 남긴다. Worker의 source/검증 인계와 relay/coordinator의 게시·큐·마감 소유권을 유지한다.

## 보존과 후속 운영 입력

이 Task는 격리된 local fixture 기반 제품 구현이며 실제 provider dispatch, OAuth/계정 변경, live3 열기/복사/변환, hold/quarantine 해제는 포함하지 않는다. 원 T01·T09 attempt/error/stopped/salvage와 root 사용자 AGENTS 변경을 보존한다. 과거 초안의 whole-read/SHA 복사 강제 및 process 제외 조건을 새 계약으로 가져오지 않는다.

T09 후 T01은 실제 physical source/target pin, 지원 account/model/capacity, budget 단위·누적 잔액, Crew/role과 process/profile 승인 입력을 구체화한다. Candidate별 Gate exact approval과 일반 coding process scope 승인을 혼동하거나 미래 candidate 권한을 합성하지 않는다. 준비 가능한 일을 먼저 끝내고 필요한 실제 동의만 정확한 실행안으로 확인한다. T39 read-only 또는 local fixture 승인을 실제 병렬 source write/process 권한으로 확대하지 않는다.
