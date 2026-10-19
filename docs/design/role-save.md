# 역할 행을 바꾸면 그 역할만 저장한다 (role-save)

## 0. 결과

사용자 요청(2026-10-19): 설정 `Role·모델` 탭에서 역할 행 하나의 강도를 옮겼는데 모든 역할 행에 `저장 대기`가 뜨고 전체가 저장된다. 조작한 것만 바뀌는 게 맞는 동작이다.

- 역할 행 하나를 바꾸면 서버는 그 역할의 목록만 바꾼다. 다른 역할은 설정 파일 원문 그대로 남는다. 화면에 다르게 보이던 값이 있어도 조작하지 않은 역할은 쓰지 않는다.
- 저장 상태(`저장 대기`→`저장 중`→`저장됨`)는 조작한 행에만 보인다. 행 추가·삭제·순서 바꾸기·끄기처럼 목록 전체가 바뀌는 조작은 그 역할의 행에만 보인다.
- 다른 곳에서 바뀐 설정과의 충돌은 그 역할의 해석된 목록이 바뀐 때만 409다. 상속 역할은 부모가 바뀌어 해석값이 달라졌으면 같은 역할이 바뀐 것으로 본다. 보일 모델·자가개선 등 다른 설정 저장이나 해석값에 영향이 없는 다른 역할 변경은 역할 저장을 막지 않는다.
- 상속 역할(maestro·briefer가 파일에 없어 부모를 따름)은 그 역할을 직접 바꾸지 않는 한 계속 생략되어 새 부모 값을 따른다.
- 확인: 역할 저장 계약 테스트에서 역할 하나를 저장하면 다른 역할 원문이 바이트 그대로이고, 다른 역할이 바뀐 뒤의 저장은 성공하며 같은 역할이 바뀐 뒤의 저장은 409다. 콘솔 JS 실행 테스트에서 강도 하나를 바꾸면 그 행에만 저장 상태가 보이고 요청 본문에 그 역할만 있다.

### 관측 (2026-10-19, 이 세션의 코드 확인)

- `console.js` `roleChanged`는 어느 행이 바뀌든 `autosave('roles')`를 부른다. `settingsPayload('roles')`는 `readRoles()`로 화면의 모든 역할 행을 읽어 `{revision, roles}` 전체를 보낸다.
- `views.js` `roleEntry`의 저장 상태 칸은 모든 행이 `data-save="roles"`이고 `paintSaveMarks`는 같은 kind의 칸 전부에 같은 상태를 그린다. 사용자 화면의 모든 행 `저장 대기`가 이것이다.
- `config.SaveRoles`는 파일 전체 sha256 revision을 비교하고 roles 전체를 `encodeRoles`로 다시 쓴다. 다른 설정 저장 뒤에는 revision이 달라 409가 난다. 서버 `roleWindows`는 보낸 모든 역할의 창을 검사하므로 한 행의 창 미확인이 다른 역할 저장도 막는다.

## 1. 부족한 것

1. 저장 단위가 roles 전체라 조작하지 않은 역할도 화면 값으로 다시 쓰인다.
2. 충돌 검사가 파일 전체 revision이라 무관한 변경에도 409가 난다.
3. 저장 상태가 kind 단위라 모든 역할 행에 같은 상태가 보인다.

## 2. Task

### role-save — 역할 하나씩 저장하고 저장 상태를 조작한 행에만 보인다

읽을 것: 본 설계 §0~1, DESIGN §18의 자동 저장 문단·역할 행 문단·쓰기 표(`docs/core/design/18-console.md`), §11의 역할 설정과 콘솔 역할 저장(`docs/core/design/11-config.md`).

서버:
- `/settings/roles` 입력을 `{role, before, entries}`로 바꾼다. `role`은 역할 이름, `before`는 화면이 마지막으로 받은(또는 저장한) 그 역할의 해석된 목록, `entries`는 새 목록이다. `revision` 입력은 받지 않는다. 응답은 새 파일 revision과 함께, 저장 뒤 파일에서 해석한 전체 `roles`·`roles_inherited`를 `/api/settings`와 같은 형태(`cmd/theora/console_roles.go`의 같은 함수)로 준다. 화면이 부분 상속(`maestro: {}`, curator·retro의 maestro 필드 상속 포함)으로 바뀐 다른 역할의 비교 기준을 맞추게 하려는 것이다.
- `core/config`의 역할 저장은 `rolesMu` 아래에서 파일을 읽어 해석된 현재 목록이 `before`와 다르면 `ErrConfigChanged`(409)다. 같으면 `roles` 객체에서 그 역할 키 하나만 바꾸고 다른 키의 원문은 그대로 둔다. 키 값은 지금 `encodeRoles`·`savedRole`과 같은 부모 기준으로 만든다(maestro는 implementer, briefer는 maestro, curator·retro는 maestro, implementer·reviewer는 없음). maestro·briefer가 파일에 없고 새 목록이 해석된 부모 목록과 같으면 계속 생략한다. curator·retro의 빈 목록(끄기)은 키를 지운다. 쓰기 검증은 지금처럼 `writeConfig`의 `Load`가 한다.
- 창 검사(`roleWindows`)는 저장하는 역할의 목록만 본다. 오류 문구의 `roles.<name>[<index>]` 형식은 유지한다.
- 이 경로 밖의 `SaveRoles` 호출자가 없으면 전체 저장 함수는 지운다(중복 금지).

브라우저(`console.js`·`views.js`):
- `roleChanged`는 바뀐 역할 이름과, 행 하나의 필드(모델·강도·Fast·창)만 바뀐 경우 그 행 index를 받는다. 자동 저장 kind는 `role:<name>`이며 공용 500ms 타이머·직렬 큐는 그대로 쓴다. 본문은 `{role, before: state.settings.roles[name], entries: readRoles()[name]}`이다. 성공하면 응답 revision을 지금처럼 반영하고, 응답의 `roles`·`roles_inherited`로 `state.settings.roles`·`roles_inherited`를 바꾼다(대기 중 초안이 있는 역할의 화면 값은 건드리지 않는다). 같은 kind의 후속 초안이 보낸 본문과 같은 `before`를 갖고 있으면 후속 초안의 `before`를 보낸 `entries`로 바꾼다(지금 revision 연쇄와 같은 방식, `console_account_table_test.mjs`의 연속 저장 동작 유지).
- 상속 표시: 지금의 `roles_inherited` 전체 비교 코드는 응답 값으로 대체한다. 부모를 저장하면 조작하지 않은 상속 역할은 저장하지 않고 화면과 비교 기준만 응답의 새 해석값을 따른다.
- 클라이언트 검증(`validRoles`·창 표시)은 저장하는 역할의 행만 본다. 다른 역할의 미선택 행·미확인 창은 그 역할 저장만 막는다.
- 역할 행 저장 칸은 `data-save="role:<name>"`과 행 index를 갖는다. 저장 상태는 조작한 행 index 집합을 갖고, 한 요청에 합쳐진 편집의 index는 합집합이다. 목록 전체 조작(추가·삭제·순서·끄기)이 섞이면 그 역할의 모든 행이다. 상태는 그 집합의 행에만 그린다. 400 오류의 `roles.<name>[<index>]` 행 안내는 그대로다.
- 409는 지금처럼 초안·큐를 정리하고 최신 설정을 다시 읽어 안내한다.
- 생산 변경 예상: Go 약 40줄 순감 또는 동등, JS 약 25줄. 새 dependency·timer·API 경로는 더하지 않는다.

테스트:
- `cmd/theora` Go 테스트 줄은 상한(`core/policy/tests_test.go`)에 닿아 있으므로 `/settings/roles`를 쓰는 기존 Go 계약 테스트(`console_write_contract_test.go`, `console_model_save_contract_test.go`, `console_contract_test.go`)는 새 본문 형식으로 제자리에서 바꾸고 줄을 늘리지 않는다.
- `core/config/contracts_test.go`의 `SaveRoles*` 검사를 역할 저장 계약으로 바꾼다: 다른 역할·다른 키 원문 보존, 다른 역할 변경 뒤 저장 성공, 같은 역할 변경 뒤 409, 상속 역할 생략 유지, 잘못된 목록은 파일 불변. 동시 저장 검사는 같은 역할 두 저장 중 하나만 성공으로 바꾼다. `core/config` 상한 안에서 기존 검사를 바꾸는 방식으로 한다.
- `.mjs` 실행 테스트(역할 행을 다루는 기존 fixture)에서 강도 하나를 바꾸면 그 행에만 `저장 대기`가 보이고 POST 본문이 그 역할 하나라는 것, 순서 바꾸기는 그 역할 행에만 보인다는 것을 확인한다.
- 전체 검사는 gate가 한다.

DESIGN:
- §18 자동 저장 문단: roles 항목을 "역할별 kind, 그 역할 목록의 before 비교로 충돌 검사, 저장 상태는 조작한 행(목록 조작은 그 역할 행)"으로 고친다. "roles·models·retro는 revision으로" 문장은 models·retro만 남긴다.
- §18 쓰기 표 `/settings/roles` 본문을 `{role,before,entries}`로 고친다.
- §11 콘솔 역할 저장 문장을 역할 하나 교체·다른 키 원문 보존·상속 생략 유지로 고친다.

변경 허용 경로:
- `core/config/roles.go`
- `core/config/contracts_test.go`
- `cmd/theora/console_write.go`
- `cmd/theora/console_settings.go`
- `cmd/theora/console_roles.go`
- `cmd/theora/console_write_contract_test.go`
- `cmd/theora/console_model_save_contract_test.go`
- `cmd/theora/console_contract_test.go`
- `cmd/theora/console/console.js`
- `cmd/theora/console/views.js`
- `cmd/theora/console_account_table_test.mjs`
- `cmd/theora/console_toolbar_test.mjs`
- `cmd/theora/console_engine_menu_test.mjs`
- `docs/core/design/18-console.md`
- `docs/core/design/11-config.md`

touches: `core/config/roles.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_roles.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/18-console.md`, `docs/core/design/11-config.md`. deps: 없음.

완료 조건:
- 역할 하나를 저장하면 설정 파일의 다른 역할 키와 다른 최상위 키 원문이 바이트 그대로다.
- 보일 모델 저장 또는 대상 역할의 해석값을 바꾸지 않는 다른 역할 저장 뒤에도 역할 저장이 성공하고, 같은 역할이 바뀐 뒤(생략된 maestro라면 implementer가 바뀐 뒤)의 저장은 409다.
- 첫 저장 처리 중 같은 역할을 다시 바꾸면 두 번째 저장도 409 없이 성공한다.
- 다른 역할에 미선택 행이 있어도 대상 역할 저장이 나간다.
- maestro·briefer가 생략된 설정에서 implementer를 저장하면 둘 다 계속 생략된다.
- 실제 `console.js` 실행에서 강도 하나를 바꾸면 그 행에만 저장 상태가 보이고 POST 본문은 그 역할 하나다.

brief — 왜: 역할 행 하나를 바꿔도 화면의 모든 역할이 파일 전체 revision으로 통째로 저장되어, 조작하지 않은 역할이 다시 쓰이고 무관한 변경에 409가 나며 모든 행에 저장 상태가 뜬다. 무엇을: 역할 하나씩 저장하고 충돌은 그 역할만 검사하며 저장 상태는 조작한 행에만 보인다. 어떻게: `/settings/roles`를 `{role,before,entries}`로 바꿔 서버가 roles의 키 하나만 교체하고, 화면은 `role:<name>` kind와 행 index로 저장·표시한다.

## 3. 착륙 뒤 운영자 확인

- 재빌드 뒤 설정 `Role·모델` 탭에서 강도 하나를 옮겨 그 행에만 `저장 대기`→`저장됨`이 보이고, 설정 파일에서 그 역할만 바뀌었는지 본다.
