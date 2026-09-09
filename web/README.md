# 운영 화면 shell

이 디렉터리는 [운영 UI 화면 계약](../docs/ui-design.md#2-화면-구조)의 presentation owner다. 작업 데이터, command receipt, credential, scheduler를 소유하지 않는다. 승인 v2 HTML 본문은 저장소에 없으므로 [보존된 reference 계약](../docs/mockups/README.md)을 구현하며 pixel-identical 복제를 주장하지 않는다.

## 제공과 소비

`bridge.StartLocalAPI`가 반환하는 loopback origin의 `/`에서 shell을 제공한다. `web.Assets`는 다섯 정적 파일만 Go binary에 embed한다. 별도 npm dependency, asset server, 외부 font/CDN은 없다. 정적 shell에는 Project identity나 bearer를 넣지 않는다. API의 POST/Origin/Host/session 검증은 그대로 유지한다. 브라우저의 bearer 전달·실제 owner view 연결은 후속 composition에서 구현하며 이 화면은 의도적으로 `데이터 미연결`에서 시작한다.

`main.js`의 `mountShell(root)` 반환값을 소비해 owner view를 연결한다.

- `slot(name)`: `scope`, `tasks`, `detail`, `history`, `project-settings`, `global-settings`의 DOM container. 해당 owner가 내용을 렌더링한다. 화면 이동은 container를 재생성하지 않는다.
- `setProject(identity)`: 현재 Project 표시만 변경한다. HTML로 해석하지 않는다.
- `navigate('work' | 'history' | 'settings')`: 해당 영역을 보이고 제목으로 focus를 이동한다. scope/selection/Run을 변경하지 않는다.
- `openDetail(trigger)` / `closeDetail()`: 상세 표시와 focus 복귀만 소유한다. 실제 선택은 Task view가 소유한다. 좁은 화면은 작업 영역 위의 비모달 상세로 전환한다. 닫기 버튼과 상세 내부 Escape를 제공하고 owner dialog/popover의 Escape는 가로채지 않는다.
- `setFreshness('disconnected' | 'loading' | 'stale' | 'error' | 'current', reason)`: API view가 판정한 조회 상태·안전한 설명을 표시한다. `current`는 연결 장식을 숨긴다. 이 함수는 command를 활성화하지 않는다. 실제 mutation control의 disabled 판단은 owner revision·authority·pending 상태를 소비하는 해당 view의 책임이다.

예를 들어 Task view는 `shell.slot('tasks')`에 owner projection을 표시하고 선택 이벤트에서 `shell.openDetail(taskButton)`을 호출한다. 닫거나 설정 화면으로 이동해도 view가 보유한 선택과 상세 DOM은 보존된다. 재연결에서는 [execution projection 계약](../docs/execution-projections.md)을 소비하며 이 shell이 cursor나 snapshot을 조작하지 않는다.

`themes.css`는 배경·표면·텍스트·경계·선택·focus와 공통 간격 token을 소유한다. 10가지 테마는 현재 document에만 적용되며 local storage를 사용하지 않는다. 상태는 기호+텍스트, 현재 화면은 `aria-current`+`선택됨`+테두리로 구분한다. 테마 변경은 실행 설정 저장이 아니다.

## 검증

```text
cd web
npm run check
npm run build
```

`npm run build`는 구문 검증과 Go embed package 검증을 수행한다. 실제 서버 binary에 포함할 때는 저장소의 기존 Go build를 사용한다. 설치할 dependency나 생성할 dist 디렉터리는 없다.

브라우저 회귀는 설치된 Chromium/Edge를 사용한다. `BROWSER_PATH`에 executable 경로, `TASK_TMP`에 relay가 지정한 scratch 경로를 지정한 뒤 `web`에서 `npm test`를 실행한다. 브라우저 profile과 네 개의 작업/설정 화면 screenshot은 scratch에만 남는다. 테스트는 브라우저를 종료하고 listener를 join한다. Fixture Task는 테스트에서만 주입한다.

Focused HTTP 검증은 `go test ./internal/bridge -run TestLocalAPI -count=1`이다. 정적 자산 allowlist, API 인증 유지, 잘못된 Host/cross-site 거부와 shell 보안 header를 검증한다. 브라우저 회귀는 native keyboard, focus, 상세 닫기·선택 보존, 320px 화면, 모든 테마의 WCAG AA 텍스트 대비, 실제 조회 상태 표시, 자동 API 호출·storage 부재를 확인한다. 실제 backend 실행 acceptance는 후속 작업이며 이 shell의 통과로 대체하지 않는다.
