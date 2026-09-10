# UX 개선의 정규 AR 실행

## 범위와 정본

사용자의 2026-09-11 결정 “그냥 AR로 마저 진행하자”에 따라 [UX epic #197](https://github.com/almightie0214/igor-theora/issues/197)과 하위 #198–#213을 기존 정규 AR로 실행한다. 요구사항과 완료 조건은 각 GitHub Issue의 전체 본문이 정본이며, 이 문서는 실행 순서와 통합 경계만 정한다. Issue 작성 당시의 큐 미변경 범위는 이번 명시적 큐 편성·AR 실행 승인으로 대체됐다.

`M12`는 AR가 요구하는 작업 ID 묶음이며 새 GitHub milestone이나 내부 계약 revision이 아니다. [TASKS](../handoff/TASKS.md)는 최소 실행 projection이다. 기존 완료 체크와 원 attempt·salvage는 보존한다. Theora로 UX 개발을 실행하는 방안은 취소됐다. 원 M9/샘플 실행, 실제 미정산 effect·quarantine의 재개·복사·초기화·정산과 미래 C1–C7은 이 범위에 포함하지 않는다.

## 순서와 책임

모든 항목은 `{solo}`로 직렬 실행한다. `web/shell.css`, 설정 양식, `task-graph.js`, `tasks.js`와 선택·저장 모델을 공유하므로 Task별 독립 worktree와 순차 통합을 사용한다. 아래 앞 항목의 검증·통합 결과 위에서 다음 항목을 시작한다. 표의 경로는 조사 출발점이며 관련 owner 호출부와 회귀의 수정을 제한하는 write allowlist가 아니다.

| AR 작업 | 요구사항 정본 | 구현·통합 책임과 선행 이유 |
| --- | --- | --- |
| M12-T01 | [#207 상태·이유·복구](https://github.com/almightie0214/igor-theora/issues/207) | Flow 상태/실제 중단 이유와 `task-graph`, `tasks`, `activity-view`, `run-detail` 표시를 대조한다. parked의 사용자 합의를 추정하지 않고 이후 화면이 공유할 상태·행동 계약을 정리한다. |
| M12-T02 | [#203 그래프 복원](https://github.com/almightie0214/igor-theora/issues/203) | `task-graph`, layout/viewport와 CSS. T01의 상태를 유지하며 원본 그래프를 직접 브라우저로 보고 복원한다. |
| M12-T03 | [#204 복수 종료점](https://github.com/almightie0214/igor-theora/issues/204) | 그래프/목록 체크박스, 공통 선택 모델과 scope preview. T02 뒤 본문 상세·체크·승인을 분리한다. |
| M12-T04 | [#205 목록 복원](https://github.com/almightie0214/igor-theora/issues/205) | `tasks` 목록 전용 DOM/CSS. T03(#204)의 선택 모델을 사용하고 원본 list 모드를 직접 브라우저로 본다. |
| M12-T05 | [#206 패널·표시 설정](https://github.com/almightie0214/igor-theora/issues/206) | shell, CSS, viewport. 그래프/목록 결과 위에 양쪽 drag·키보드 resize와 비밀 없는 표시 설정 복원을 연결한다. |
| M12-T06 | [#200 로그인·로그아웃](https://github.com/almightie0214/igor-theora/issues/200) | 계정/rotation 화면과 Studio 연결·catalog·프로젝트 허용 계정 경로. 모델 선택보다 먼저 계정 사용 가능성을 해결한다. |
| M12-T07 | [#201 시스템 reserve](https://github.com/almightie0214/igor-theora/issues/201) | Crew route와 Studio capacity, 역할 폼. 컨텍스트 관측·정책 책임을 고정하고 브라우저 수동/숨은 숫자를 제거한다. |
| M12-T08 | [#199 모델·effort·Fast](https://github.com/almightie0214/igor-theora/issues/199) | 단일 역할 편집기와 owner catalog/query, Crew route → 새 Run binding → codec wire를 연결한다. T06/T07의 계정·시스템 reserve를 사용한다. |
| M12-T09 | [#198 에이전트 진입점](https://github.com/almightie0214/igor-theora/issues/198) | activity/settings/role 화면. T08의 단일 편집기를 에이전트 페이지에 배치하고 중복 저장 경로 없이 역할 비교·편집을 완성한다. |
| M12-T10 | [#202 기본 실행·예산](https://github.com/almightie0214/igor-theora/issues/202) | project-settings와 Flow/Studio 설정 경계. T07(#201) 이후 기본값·선택 제한·단위·집행 가능성과 재개 소비를 검증한다. |
| M12-T11 | [#209 일반 작업 등록](https://github.com/almightie0214/igor-theora/issues/209) | tasks 입력과 Flow publish. JSON 없는 제목·내용·선행 입력을 제공하며 등록과 실행 승인을 분리한다. |
| M12-T12 | [#210 경로·동작 권한](https://github.com/almightie0214/igor-theora/issues/210) | project-settings와 기존 owner preview/승인. 서버가 실제 실행 경로·capability·origin을 binding하며 사용자가 해시를 복사하지 않는다. |
| M12-T13 | [#212 상세·대화·이력](https://github.com/almightie0214/igor-theora/issues/212) | run-detail, lane-messages, activity-view. T01(#207)의 상태·이유를 재사용하고 현재/과거 실행과 전달 evidence를 구분한다. |
| M12-T14 | [#211 초안·미확정 결과 복구](https://github.com/almightie0214/igor-theora/issues/211) | 각 기존 설정/작업/scope/메시지 controller에 저장·충돌·재접속 복구를 연결한다. 앞서 바뀐 모든 입력 경로의 identity·receipt·프로젝트 격리를 검사한다. |
| M12-T15 | [#208 사용자 언어](https://github.com/almightie0214/igor-theora/issues/208) | 앞선 화면의 정상/오류/읽기 전용 표시를 직접 확인하고 남은 내부 사양 노출을 정리한다. 각 선행 Task도 구현 시 사용자 언어를 적용하며 문구 정리를 이 항목까지 유예하지 않는다. |
| M12-T16 | [#213 종합 검증](https://github.com/almightie0214/igor-theora/issues/213) | 모든 선행의 국소 근거를 재사용하여 핵심 흐름·오류 복구·접근성과 원본 그래프/목록 비교의 남은 연결부를 검증한다. 이번 AR 실행의 마지막 항목이다. |

각 worker는 자신의 Issue 전체와 epic, 이 문서, 관련 현재 README/docs/source를 읽는다. 연결부가 크면 기능의 실제 책임별로 분리하며 generic manager, 무의미한 파일 분할, owner 정본의 직접 교차 쓰기를 만들지 않는다. 이번 큐는 동일 화면 변경의 직렬화이며 제품의 병렬 실행 동작을 줄이는 설계가 아니다.

## 구현·검증 계약

- [AGENTS.md](../../AGENTS.md)의 단일 현재 계약과 Flow/Crew/Studio/Maestro 소유권, [구조 정책](../code-structure-policy.md), [실행 예산](../agent-run-budget.md)을 따른다. 내부 호환 분기·migration을 추가하지 않고 현재 source/config/fixture/test/docs를 함께 수정한다. 미지정 max_steps는 count-unbounded다.
- T08은 공식 Codex Fast 문서와 현재 OAuth catalog/profile evidence를 확인한다. effort·경량 모델과 독립된 Fast를 임의 문자열 치환으로 구현하지 않고 실제 encoded service_tier까지 검증한다. 이 제품 UX 요구는 AR worker의 현재 provider/model/effort 설정을 override하라는 뜻이 아니다.
- T02/T04는 구현 전에 `G:/Download/theora-ui-mockup-v2.html`을 실제 브라우저로 열어 해당 graph/list 모드를 확인한다. SHA-256은 `cd5d125cfd07c9af9d39a1ca24584e63d55009d815b9f26e5764cade88e935c0`이며 [목업 안내](../mockups/README.md)의 재제공본이다. 원본이 없거나 다르면 동일 자료를 확보하기 전 시각 완료를 주장하지 않는다. 설명문·simulator는 사용자 명령이나 lifecycle 정본이 아니다.
- 그래프는 14/28개와 실제 selfhost 형태 분기·합류, 목록은 원본 행 구조·밀도·여백·테두리·타이포·펼침·선택을 동일 데이터/viewport에서 나란히 비교하고 실제 UI 이미지를 해당 PR에 남긴다. 고정 mock 좌표·scheduler 복사, CSS 이름 유사성이나 임의 재디자인으로 통과하지 않는다. T03/T05 등 후속 변경이 시각 결과에 영향을 주면 해당 영향만 확인하며 T16에서 최종 그래프/목록을 다시 대조한다.
- Task별 관련 focused 회귀와 직접 화면 검증을 수행한다. T16은 로그인 → 모델/effort/Fast → 기본 설정 → 작업 등록 → 복수 종료점 preview/승인 → 병렬 진행/검토, 오류·초안·재접속, 대표 데스크톱/320px·확대·키보드·스크린리더 명명·터치·모든 테마를 Issue #213 기준으로 확인한다. 기존 M9/샘플 data/실행host를 재사용하거나 실제 미정산 상태를 자동 보정하지 않는다.
- 각 구현은 independent Reviewer pass, fresh 구조 gate(JSON stdout/diagnostic stderr 보존), reviewed tree identity, non-force 통합, target ref 확인 뒤 완료한다. T16의 새 finding은 수정·해당 영향 재검증·독립 재검토한 뒤 판정하며 검증 명목의 새 기능/숨은 budget을 추가하지 않는다.
- 개발 진행은 해당 Issue, 변경·검토·검증·통합은 해당 PR에 한 번 기록하고 연결한다. Worker는 TASKS/COORDINATION의 공용 큐·조율 기록을 수정하지 않는다. TASKS 완료 체크는 정상 AR 경로가 관리하고 UX 단계 마감은 coordinator가 검증 근거를 확인한다. 기록만 바뀌면 구현 테스트·리뷰를 반복하지 않는다.

## 실행과 종료

Coordinator는 편성 후보의 독립 리뷰·fresh 구조 gate·exact tree를 확인하고 non-force 통합 및 target ref 확인 뒤, 정확한 프로젝트 `C:/work/igor-theora`를 명시한 정상 AR `run_to` API로 `M12-T16`까지 시작한다. 첫 active task는 M12-T01(#207)이다. 실행 전 현재 idle/active wave와 미완료 큐를 대조하고 receipt를 보존한다. 현재 AR 모델 설정을 유지한다.

기존 `.relay/m6-coordinator/bridge.mjs`의 단일 native queue producer를 현재 조율 작업으로 이관한다. UX 작업의 오류/중단과 M12-T16 종료를 수신하도록 이벤트 필터를 맞추고 기존 오류 baseline을 대조해 재처리하지 않는다. 새 app-server나 주기적 모델 polling automation을 만들지 않는다. 정상 진행은 조용히 두고 오류·예기치 않은 정지·종료·필수 사용자 조치에만 대응한다.

**M12-T16(#213)이 종료 경계다.** 종합 검증과 finding 해소·통합 근거를 확인해 UX 단계만 마감하고 멈춘다. 이후 C1–C7, 원 M9/샘플 또는 미등록 작업을 자동 시작하지 않는다. 오류 시 [조율 계약](../handoff/COORDINATION.md)의 진단/복구/구조적 harness 오류 외주 절차를 따르며 원 attempt·salvage와 실제 미정산 효과를 보존한다. 사용자 새 중지·취소가 있으면 해당 지시가 우선한다.
