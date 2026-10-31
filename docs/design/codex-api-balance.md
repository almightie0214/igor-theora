# Codex API 잔액을 공용 포털에 연결한다 (codex-api-balance)

Codex API 키 계정도 기존 포털 로그인·조회·저장·화면으로 같은 조직의 OpenAI 잔액을 보인다.

## 0. 결과와 확인

### 요청과 공통 결정
- 대화 151의 최초 요청: "codex api credit 이 안보여." 사용자는 `https://api.openai.com/v1/dashboard/billing/credit_grants`의 `object:credit_summary`, `total_available:166.8905086`, `total_granted:169`, `total_paid_available:0`, `total_used:2.1094914`를 제공하고 출처를 "로그인 브라우저야"라고 확인했다. 인증 방식까지 확인된 것은 아니다.
- 사용자는 별도 대시보드 로그인·키 조직 잔액·마지막 확인·실패 표시 방향에 동의하면서 "이미 다른 프로바이더에 있는 기능이니까, 새로 만들지 말고 잘 공통화 해봐"라고 결정했다. 기존 공용화를 확인한 뒤 "그래. 작게 해"라고 축소를 요청했다. 두 결정은 Goal 전체에 적용한다.
- Hive·Claude 공용 포털은 이미 있다. 공급자별 인증·주소·응답 해석 차이만 추가한다. 기반 공용화와 브라우저 수집을 독립 Task로 만들지 않는다.
- `openai-api-key` §0의 공통 결정인 기존 codex provider 사용, 모델 호출용 API 키 유지, 비용 한도는 OpenAI 대시보드 책임을 유지한다. 조직 헤더는 잔액/조직 확인에만 쓰고 모델 요청에는 추가하지 않는다.

### 전체안과 관련 책임
상위 정본은 이 대화와 `docs/design/openai-api-key.md` §0·§3이다. 별도 전체안은 제공되지 않았다. 이 Goal은 키 연결 뒤 남은 잔액 표시만 소유하며 done Task를 다시 배정하지 않는다. defect_of는 없다.

이번 입력의 후보별 Related goals에 제공된 현재 등록 카드·done 상태·Task spec·실제 deps와 다음 정본 단락을 대조했다.
- `openai-api-key/openai-key`: 정본 §0·§2·§3. 키 등록·공개 API 호출·소진 전환을 공급하고 잔액은 제외한다. 이 Goal은 모델 전송과 done Task를 바꾸지 않는다.
- `claude-balance/claude-credits, claude-portal`: 정본 §0·§2.0–§2.3·§4. 쿠키 HTTP와 키 조직, 포털 표·로그인·조회·삭제·표시의 공용화를 공급한다. 기존 쿠키 계약을 유지하며 공급자 하나를 더한다.
- `hive-balance/portal-balance, portal-poll, portal-browser, portal-login`: 정본 §0·§2.1–§2.4와 현재 소스. 전용 프로필·사용자 로그인·단일 30초 작업자·파일 잠금과 수명을 공급한다. 완료된 기반을 재구현하지 않는다.
- `usage-analysis/quota-history, usage-api, usage-surface`: 정본 §0·§3·§5·§6. 최신 관측·이력·기존 잔액 표시를 공급한다. writer와 화면만 소비하며 schema·산식·필터·그래프는 바꾸지 않는다.

제공된 관련 Task는 모두 done이다. 다른 Goal의 결과·deps·책임을 이동하지 않고 교차 Goal deps도 더하지 않는다. 두 일반 Task 사이의 선행은 HTTP/자료 계약의 실제 소비 하나다. 추가 CLI 재조회는 hive-balance·usage-analysis만 성공했다. claude-balance·openai-api-key는 tool_denied로 실행되지 않았으므로 재조회 성공으로 적지 않는다. 제공된 현재 카드와 파일 대조를 그 CLI 성공으로 바꾸지 않으며 추가 재조회 여부를 사용자에게 알린다.

### 관찰 가능한 완료 상태
1. Codex API 키 행이 기존 `포털 로그인`·`다시 로그인`·pending·오류를 쓴다. 사용자가 전용 Chrome/Edge 창에서 로그인하고 닫으면 키와 같은 조직으로 확인한 세션만 연결된다.
2. 계정 표와 사용현황 패널이 기존 잔액 부품으로 total_available을 USD 소수 둘째 자리까지 표시한다. 표본은 `잔액 $166.89`, 실제 0은 `잔액 $0.00`이다. 누락·미관측·실패는 0과 구별한다.
3. 기존 수동 조회와 단일 30초 작업자를 쓴다. 실패는 마지막 성공 잔액·시각을 유지하고, 세션 거부는 `포털 로그인 필요`와 재로그인으로 처리한다. 관측 시각·조회 완료·오류의 마지막 확인 표시는 현재 부품의 계약 그대로다.
4. 잔액 0이나 포털 실패로 모델 API 키·계정 상태·소진 전환을 바꾸지 않는다. ChatGPT OAuth와 Hive·Claude 쿠키 연결을 유지한다.
5. 로그인·삭제·늦은 응답은 기존 계정별 잠금과 파일 우선 규칙을 따른다. 새 작업자·저장소·설정·화면·수동 토큰 입력은 없다.

### 검증 시점
- 검토 전 필수: 구현자가 후보 gate에서 고정 HTTP·loopback CDP·가짜 브라우저·임시 홈/SQLite·기존 Node DOM 계약을 실행하고 검토자가 후보 revision과 gate 원문을 대조한다. theora.gate.json이 있으므로 추가 checks는 []이며 전체 검사는 gate가 한다. 테스트 준비에 운영 자격·DB·실제 로그인은 쓰지 않는다.
- 착륙 뒤 운영 관찰: Goal done 및 새 엔진/UI 적용 뒤 이 PC의 운영 세션이 확인하고 실제 로그인은 사용자가 한다. 같은 조직의 대시보드와 금액, 수동/주기 갱신·재로그인·다른 조직 거부·브라우저 정리·엔진 정지를 관찰한다. 0·만료·형식 오류·경합은 fixture로 검사하며 실제 크레딧 소진 실험은 하지 않는다.
- 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §5.1·§5.3·§5.5, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)의 상태·언어·안전성·맥락 유지 규칙을 따른다. [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 운영 세션이 1440×900·1024×768·390×844 × 라이트·다크를 확인한다. `.theora/evidence/codex-api-balance/`에 판본·환경·금액 대조·비밀을 가린 캡처·미확인을 남긴다. 자격·CDP·헤더 원문은 남기지 않고 세션 파일은 존재·mtime만 관찰한다.
- 이 대화에서 gate·테스트·실제 로그인·인증된 OpenAI 조회를 실행하지 않았다. Base 확인 실패를 특정 main의 통과로 바꾸지 않는다.

## 1. 현재와 결과 사이의 부족한 것

1. Codex 키 preset에는 ModelsURL만 있고 잔액 조회가 없다(`core/codex/options.go:11–26`). 재사용할 Client.Organization은 응답 헤더가 Claude로 고정된다(`core/codex/query.go:142–153`; `core/codex/client.go:18–36`). HTTP Task가 이 차이를 맡는다.
2. Portal 자료와 GET은 Org·Cookies와 Cookie 인증만 안다(`core/codex/portal.go:37–41,132–167`). 제한·redirect 거부·쿠키 갱신·가림은 이미 공용이다(`:23–24,170–191`). 기존 실행부에 좁은 인증 선택과 OpenAI 파서만 더한다.
3. 브라우저·로그인은 공용이지만 세션 읽기는 쿠키 한 명령이다(`cmd/theora/portal_browser.go:141–160,196–226`; `cmd/theora/portal_login.go:108–140`). 송신 길이도 짧은 형식에 고정된다(`portal_browser.go:229–272`). 인증 읽기에 필요한 최소 확장은 실제 소비자와 같은 연결 Task에서 한다.
4. 포털 표에는 Hive·Claude만 있다(`cmd/theora/portal_file.go:38–55`). 세션 경로·잠금·잔액 호출·파일 우선 쓰기는 이미 하나다(`:57–89,95–120,137–161`). 작업자도 표를 순회해 기존 writer에 저장한다(`cmd/theora/child_signals.go:214–255,303–325`). portal/tracked·버튼·잔액도 공급자 중립이다(`cmd/theora/console_accounts.go:43–51`; `cmd/theora/console/views.js.d/34-accounts.js:13–20`; `cmd/theora/console/views.js.d/22-quota.js:35–37,49–54`). 타이머·DB·UI 생산 코드의 새 구현은 필요 없다.
5. 현행 문서는 Hive·Claude와 쿠키 방식만 기술한다(`docs/core/design/08-providers.md:11–18,36–44,178–196`; `docs/core/design/13-security.md:54–71`; `docs/core/design/18-console.md:459–463,505,584`). 동작을 바꾸는 Task가 해당 절을 제자리 갱신한다.

30초·15초/64KiB·CDP 10초/1MiB는 기존 상수다(`portal_file.go:18–22`; `core/codex/portal.go:23–24`; `portal_browser.go:33–38`). 새 상한·성능 측정은 없다. Task 줄 수는 축소한 구현의 계획 추정이다.

## 2. 잔액 요청과 조직 확인

Portal에 선택 SessionKey(`session_key`, omitempty)만 더한다. 기존 쿠키 파일은 그대로 읽히며 OpenAI 파일에는 Org와 브라우저 세션 키만 저장한다. 플랫폼 쿠키·임의 헤더 map은 보관하지 않는다.

`core/codex/portal_codex.go`의 Portal.CodexBalance는 CodexPortalBase(`https://api.openai.com`)의 GET `/v1/dashboard/billing/credit_grants`를 읽는다. 이 메서드만 SessionKey의 Bearer와 Org의 OpenAI-Organization을 보낸다. 자격 누락·헤더 값 오류는 송신 전에 거부하며 모델 API 키·ChatGPT OAuth를 쓰지 않는다.

Portal.get의 기존 쿠키 의미는 유지한다. HTTP 실행·제한·redirect 거부·오류 분류·가림만 작은 비공개 함수로 공유한다. 쿠키와 Codex 세션 두 방식의 명시적 선택이지 인증 프레임워크가 아니다. Hive·Claude는 SessionKey를 보내지 않는다. Codex는 플랫폼 쿠키를 보내거나 API 응답 쿠키를 플랫폼 세션으로 저장하지 않는다. 오류 가림에는 보낸 세션 키·응답 쿠키를 포함한다. 401/403은 ErrPortalLogin, 그 밖은 기존 HTTP/연결 오류이며 재시도·인증 대체는 없다.

total_available은 실제 제공된 유한한 0 이상 JSON 숫자여야 한다. 누락/null/문자열/음수·잘못된 JSON은 ErrQuotaFormat이다. 원래 값이 양수면 usable, 정확히 0이면 none이며 표시 반올림으로 판정을 바꾸지 않는다. object가 있으면 credit_summary인지 확인한다. grants·total_used·total_granted·total_paid_available은 대신 쓰거나 합산하지 않는다.

Options.OrganizationHeader는 Claude 키의 anthropic-organization-id와 Codex 키의 openai-organization을 지정한다. Client.Organization은 기존 ModelsURL/CheckAccess·15초·NoRefresh 경로에서 해당 응답 헤더만 읽는다. 미지원·누락·부적절한 값은 오류이며 기본 조직을 추정하지 않는다. 모델 송신 헤더·프로젝트 선택은 그대로다.

참고: [OpenAI API Overview](https://developers.openai.com/api/reference/overview)의 Debugging requests는 앞선 초안에서 읽은 자료이며 이번에는 재조회하지 않았다. 실제 ModelsURL의 조직 헤더는 미확인이다. 이번에 다시 읽은 [CodexBar OpenAI 문서](https://github.com/steipete/CodexBar/blob/main/docs/openai.md)는 billing 경로가 현행 공식 API 참조 밖이라는 설명만 참고한다. 일반 키/Admin API 대체 흐름은 가져오지 않는다.

## 3. 기존 로그인 흐름에 연결

### 3.1 공유 범위
포털 표·portalSessionPath, portalLogin의 잠금·UI 작업 경계·pending·저장·wake를 유지한다. Hive·Claude는 기존 쿠키 읽기, codex만 요청 인증 읽기를 사용하도록 작은 세션 읽기 연결을 더한다. Chrome/Edge 선택·프로필·창 닫힘·headless 수명은 기존 portal_browser.go가 계속 소유한다.

두 읽기가 함께 쓰는 headless 수명·loopback Upgrade·frame 송수신만 추출한다. 연결 코드는 portal_devtools.go로 옮기고 기존 쿠키 소비자도 이를 쓴다. 독립 기반 Task·범용 명령/이벤트 라우터는 없다. 긴 송신 길이는 writeMaskedText의 원인 위치에서 고친다. 기존 완성 text frame·1MiB·10초 제한을 유지하고 ctx 취소·성공·실패 모두 연결과 브라우저를 정리한다.

### 3.2 작은 인증 읽기 후보
로그인 창은 `https://platform.openai.com/settings/organization/billing/overview`를 연다. 사용자가 닫은 뒤 같은 전용 프로필의 headless 브라우저에서 잔액 요청 인증만 읽는다.

portal_codex_session.go는 loopback DevTools의 `PUT /json/new?about:blank`로 페이지 하나를 만들고 그 페이지 WebSocket에 직접 연결한다. 반환 주소는 같은 loopback 포트의 page 경로여야 한다. Network를 켠 뒤 고정 대시보드 주소로 탐색한다. 다중 target/sessionId 전달 체계는 만들지 않는다. 해당 페이지의 정확한 HTTPS GET `https://api.openai.com/v1/dashboard/billing/credit_grants`와 2xx 응답을 requestId로 연결해 Bearer·조직만 얻는다. 다른 목적지·method·실패 응답의 자격은 채택하지 않는다. 요청·추가 헤더·응답 순서는 바뀔 수 있으므로 같은 requestId만 결합하고 누락·충돌은 실패다. 전체 헤더·CDP 원문은 저장/출력하지 않는다.

이는 서비스 인증을 확인한 사실이 아니라 구현 후보다. 실제 헤더·headless 재방문·해당 페이지의 billing 요청 발생·키 조직 헤더·세션 수명은 미확인이다. fixture로 실제 성공을 주장하지 않는다. 쿠키 인증을 추정하거나 storage를 뒤지지 않는다. 후보가 실제 인증과 맞지 않으면 fallback이나 기반 공사를 더하지 않고 설계 변경을 질문한다. 실제 로그인과 대조 시점은 기존 §0의 착륙 뒤 운영 관찰로 유지한다.

### 3.3 저장·조회·표시
기존 로그인 잠금 안에서 키 조직과 브라우저 조직을 대조하고, 일치한 Org/SessionKey로 첫 CodexBalance가 성공한 뒤만 0600 temp+rename 저장한다. 불일치·미확인·취소·실패는 이전 세션을 덮지 않는다. 완료 뒤 기존 quota 신호가 즉시 갱신을 요청하며 엔진 정지는 로그인 실패가 아니다.

오류의 "Claude 아니면 Hive" 가정만 제거한다. 기존 두 공급자 문구는 유지하고 Codex는 기존 `%s 포털에 연결하지 못함`과 고정 브라우저 오류를 쓴다. 새 문구·번역 키는 없다. 주기 조회의 세션 거부는 기존 `포털 로그인 필요`다.

표에 codex가 들어가면 tracked·버튼·30초 대상·삭제는 기존 판정으로 따라온다. worker·writer·JS/CSS는 고치지 않고 기존 계약에 codex 사례만 더한다. 늦은 갱신은 현재 파일 우선, 로그인 중 삭제는 잠금 거부, 실패 관측은 마지막 성공 값 보존이다.

## 4. 하지 않는 것

- Hive·Claude 공용화 재작성, 별도 브라우저 기반 Task, 다중 target/sessionId 라우터·범용 CDP/인증 프레임워크.
- 별도 provider·저장소·DB 표·타이머·API 경로·설정·UI 부품·새 번역 문구.
- 일반 API 키 billing 시도, Admin API 사용액·토큰 단가를 잔액으로 대체하기.
- 모델 인증/본문/캐시·계정 순서·소진 규칙 변경, 잔액으로 모델 호출 선차단.
- 자동 토큰 갱신·수동 토큰 입력·키 사이 세션 공유·일상 브라우저 접근·로그인/MFA 대행·브라우저/OS 확대.
- 다른 쿠키 Domain/Path 정책·WebSocket 분할/control frame 지원 확대, 관측 백필·분석 확장·운영 DB/설정 수정.

## 5. Task

width: tasks 2 chain 2 start 1 review-deps 0

1. **`portal-balance` — OpenAI 잔액과 키 조직을 읽는다** (새 production 약 180줄 예상). 읽을 절: 이 설계 §0–§2·§4, DESIGN §2.2·§3·§8.1·§8.5·§13.2·§13.4·§14.1. 부족: 1·2·5의 자료/HTTP/조직 부분. Portal.SessionKey, 공용 HTTP의 제한된 인증 선택, CodexBalance 파서, Options.OrganizationHeader와 두 키 preset을 추가한다. 파일 IO·브라우저는 맡지 않는다. 완료 조건 테스트: TestProviderQuota에 표본→$166.89·정확한 0·표시가 $0.00인 양수의 usable, 누락/null/문자열/음수/잘못된 JSON 거부, 조직/Bearer 송신·쿠키 공급자와의 자격 미혼합, redirect·401/403·비밀 가림, 두 키 조직 헤더·누락/미지원/취소를 추가한다. 기존 쿠키 갱신·모델 송신 계약은 유지한다. 변경 허용 경로: core/codex/portal.go, core/codex/portal_codex.go, core/codex/query.go, core/codex/client.go, core/codex/options.go, core/claude/options.go, core/codex/contract_provider_quota_test.go, core/codex/contract_secret_redaction_test.go, core/codex/provider_fixture_test.go, docs/core/TESTS.md, docs/core/design/08-providers.md, docs/core/design/13-security.md. touches: core/codex/portal.go, core/codex/portal_codex.go, core/codex/query.go, core/codex/client.go, core/codex/options.go, core/claude/options.go, docs/core/TESTS.md, docs/core/design/08-providers.md, docs/core/design/13-security.md. DESIGN §8.1의 Portal 자료·§8.5의 HTTP/잔액/키 조직·§13.2의 세션 비밀·§13.4의 잔액 목적지를 같은 Task에서 현재 동작으로 고친다. deps: 없음. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 기존 포털에 OpenAI 잔액 해석과 인증 선택이 빠져 있다. 결과: 같은 HTTP 경계가 OpenAI 잔액과 키 조직을 읽는다. 방법: Portal 요청 실행과 Client.Organization을 확장하고 공급자 파서만 추가한다.

2. **`codex-portal` — OpenAI를 기존 포털 흐름에 연결한다** (새 production 약 290줄 예상과 기존 연결 코드 이동). 읽을 절: 이 설계 §0·§1·§3·§4, DESIGN §2.2·§3·§8.1·§8.4·§8.5·§13.2·§13.4·§14.1–§14.4·§18.9·§18.10·§18.11, UI 디자인 표준 §5.1·§5.3·§5.5와 UI/UX 원칙의 상태·언어·안전성·맥락 유지 규칙. 부족: 3·4·5의 연결/화면 부분. 기존 headless·연결·frame 송신을 좁게 공유하고 페이지 하나의 요청 인증 읽기를 같은 Task에서 로그인 소비자에 연결한다. 포털 표에 codex를 추가해 잠금 아래 조직 일치·첫 잔액 확인 뒤 저장한다. worker·DB·UI 생산 코드는 재사용하고 새 문구는 없다. 완료 조건 테스트: TestPortalBrowser는 기존 쿠키 읽기와 긴 명령·frame 오류·취소/정리, page 주소의 loopback 검증, 같은 requestId의 도착 순서 변형·정확한 성공 GET 채택·다른 목적지/실패/누락/충돌 거부·비밀 없는 오류를 가짜 실행기/CDP로 검사한다. TestPortalLogin은 조직 일치의 저장/재읽기·신호, 불일치/실패/취소의 이전 세션 유지, 잠금/삭제 경합·UI 종료를 임시 홈에서 검사한다. TestQuotaRefresh는 query→임시 DB→재Open에서 주기/수동 관측·정상 0·실패 뒤 마지막 값/시각/이력 유지·거부 중단·새 세션·늦은 쓰기를 검사한다. TestConsoleAccounts와 기존 TestConsoleSettings DOM 시나리오는 portal/tracked·버튼→같은 POST·pending·재로그인·오류·잔액/미관측·조회 완료를 검사한다. Hive·Claude 계약을 유지하고 OAuth/세션 없는 키는 주기 대상이 아니다. 변경 허용 경로: cmd/theora/portal_browser.go, cmd/theora/portal_devtools.go, cmd/theora/portal_codex_session.go, cmd/theora/portal_file.go, cmd/theora/portal_login.go, cmd/theora/console_write.go, cmd/theora/portal_browser_contract_test.go, cmd/theora/portal_login_contract_test.go, cmd/theora/account_quota_contract_test.go, cmd/theora/console_account_contract_test.go, cmd/theora/console_account_quota_test.mjs, cmd/theora/console_account_setup.mjs, cmd/theora/hive_login_test.mjs, docs/core/TESTS.md, docs/core/design/08-providers.md, docs/core/design/13-security.md, docs/core/design/18-console.md. touches: cmd/theora/portal_browser.go, cmd/theora/portal_devtools.go, cmd/theora/portal_codex_session.go, cmd/theora/portal_file.go, cmd/theora/portal_login.go, cmd/theora/console_write.go, docs/core/TESTS.md, docs/core/design/08-providers.md, docs/core/design/13-security.md, docs/core/design/18-console.md. DESIGN §8.1의 표/세션 읽기/로그인·§8.4의 키 삭제 적용·§8.5의 대상/표/실패·§13.2·§13.4의 브라우저 수집/세션 비밀·§18.9·§18.10·§18.11을 같은 Task에서 현재 동작으로 고친다. deps: portal-balance — Portal.SessionKey·CodexBalance·OrganizationHeader를 통한 Client.Organization 계약을 호출한다. 파일 겹침 때문의 선행은 아니다. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 공급자 표와 인증 차이만 연결하면 기존 흐름을 사용할 수 있다. 결과: Codex 키 행이 기존 포털 수명과 같은 잔액·실패 상태를 보인다. 방법: 세션 읽기와 로그인 조립만 확장하고 작업자·writer·UI를 소비한다.

줄 수는 계획 추정이다. 이동 코드를 새 기반 구현으로 중복 산정하지 않지만 실제 변경은 독립 검토가 확인한다. 예상보다 커지면 최초 방향과 원인을 대조하며 검사·조직 확인·보안을 빼거나 기반 공사를 자동 추가하지 않는다. 각 Task는 지정 DESIGN 절을 제자리 수정하고 §3의 구조·import·시계·이름 규칙을 지킨다. 등록 시 마지막 goal-review는 엔진이 자동 추가한다. 후속이 새 엔진 동작을 필요로 하지 않으므로 switch_on_merge는 없다.
