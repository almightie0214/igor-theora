## 20. 설계 대화

설계 대화는 사용자 입력·답·첨부와 초안을 저장하고 독립 리뷰를 거쳐, 사람이 등록을 요청한 초안만 Goal로 등록하는 흐름이다. 화면의 대화 기록과 모델에 보내는 문맥은 다르다. 화면은 저장된 턴을 계속 보여 주고 모델 문맥만 예산에 맞춰 잇거나 새로 만든다. schema는 §5, agent 루프·도구 공통 계약은 §7, provider 이미지 wire·reasoning 보존은 §8, 역할 계약 요지는 §12를 따른다.

### 20.1 저장과 입력 수용

초안 정본은 `design_drafts` 표다. 대화마다 여러 초안이 있고 각 초안은 `(chat_id,id)`가 키이며 설계 Markdown과 Goal JSON을 합친 `body`, `title`, `revision`, 자기 `goal_id`·`registered_at`·`registered_run`을 가진다. 저장할 때마다 그 초안의 revision만 올리고 다른 초안과 다른 대화는 바뀌지 않는다. 대화 제목은 첫 메시지 첫 줄의 앞 60 rune으로 만들고 바꾸지 않는다. 대화·턴·첨부를 한 저장소에서 연결하므로 브라우저 전환이나 모델 문맥 압축이 대화 기록을 지우지 않는다. 미완료 턴에는 시간 만료를 두지 않는다. `design_turns.answer`는 모델 내용(리뷰 판정·요약·지적을 정리한 결과 포함)만 담고 엔진의 상태·다음 행동 안내는 `notice`에 따로 저장한다. 안내를 모델의 말로 잘못 이어 주지 않도록 어떤 모델 문맥에도 넣지 않으며, 화면·Telegram에서만 답 뒤에 빈 줄로 합친다. 답·안내·오류 중 하나라도 있으면 완료된 턴이다. 그 완료 전이가 `design_turns.unread`를 1로 만들며, `delivery`가 `steered`인 종료는 예외다. 미완료 턴과 steered 턴은 읽지 않은 답이 아니다. 표시는 writer마다 두지 않고 §5.1의 `design_turn_unread` 트리거가 판정한다. 완료 뒤의 후속 갱신은 이전 행이 이미 완료라 다시 표시하지 않는다. 목록 조회는 그 대화의 `unread=1` 턴을 `error=''`이면 읽지 않은 답, `error<>''`이면 읽지 않은 오류로 세며 `kind='telegram'`인 대화는 늘 0이다. `DesignUnreadByChat`은 목록과 같은 조건의 `unread=1` 턴을 대화별로 묶어 정상 답과 오류를 합친 수 맵으로 반환한다. Telegram 대화와 수가 0인 대화는 키가 없다. `MarkDesignTurnsRead`가 한 transaction에서 그 대화의 지정한 턴만 읽음으로 바꾸고 바뀐 수를 돌려주며, 다른 대화의 턴은 바꾸지 않고 없는 대화는 `sql.ErrNoRows`다. 읽음은 `design_chats.updated_at`을 바꾸지 않으므로 목록 순서가 바뀌지 않는다.

입력 수용과 상태 변경은 `designChatForWrite`의 SQLite writer 잠금을 먼저 얻고 판정한다. 이 잠금은 대화 행의 존재만 확인한다. Goal을 등록한 뒤에도, issue를 동기화하는 동안에도 새 입력·초안 저장·dispatch를 계속 받는다. 등록 시작 판정은 초안 표의 해당 id·revision을 같은 Goal writer transaction에서 비교하며 대화 전체를 잠그지 않는다. 수용한 입력은 옛 UI 등록이 남긴 표식과 처리 중 답을 같은 transaction에서 지운다. 거부는 잠금 쓰기까지 rollback하므로 거부된 입력·첨부가 남지 않는다.

대화의 작업 범위는 `mode`(sandbox/unrestricted)와 `folders`(JSON 배열)다. `AddDesignChat`은 호출자(`cmd/theora`)가 설정 `assistant.mode`·`folders`(키가 없으면 `DefaultAssistant()` 값)를 복사해 넘긴 범위로 시작한다. `core/store`는 `core/config`를 import하지 않으므로(§3.4) 설정 해석은 호출자가 맡고 store는 범위 검증과 저장만 한다. store의 `checkDesignChatScope`는 설정과 같은 mode·folders 규칙을 `ErrDesignChatMode`·`ErrDesignChatFolders`로 검증한다. `SetDesignChatScope`는 그 검증을 지난 범위만 저장하고, 검증 실패는 저장된 값을 바꾸지 않는다. `DeleteDesignChat`은 run이 연결된 턴 중 미완료(`answer IS NULL AND error=''`)이거나 연결 run의 `status='running'`인 턴이 하나라도 있으면 `ErrDesignChatRunning`으로 거부한다. 정지·답 저장만으로 대기 중이 되지 않고 run 정리가 끝나야 하며, 끊긴 run의 미완료 턴도 작업 중이다. run 없는 ready·queued·steer 입력과 미답 결정 카드만 있으면 대기 중이므로 함께 지운다. 이 판정은 `DesignChat.Running`이며, `designChatColumns`와 삭제 검사가 SQL 한 조각을 공유한다. writer 잠금 아래 검사와 첨부·턴·초안·대화 행 삭제를 한 transaction에서 하며 거부 시 행을 바꾸지 않는다. `goals`·`runs`·`events`는 실행 증거로 남는다. `kind='telegram'`인 대화 하나는 `TelegramChat`이 다른 종류의 단일 대화 조회와 같은 방식(읽기 먼저, 없을 때만 쓰기 잠금 안에서 생성)으로 찾거나 만들며 제목은 `Telegram`이다. 지운 Telegram 대화는 다음 글이 새로 만든다.

수용 입력은 text·첨부·model snapshot·`accepts_choices`와 전달 상태를 가진다. composer를 바꿔도 이미 수용된 입력을 소급해서 바꾸지 않는다. 변경 가능한 것은 아직 실행되지 않은 queued 입력이며 version CAS를 거치는 queue edit뿐이다. 생성 id는 화면 입력 순서일 뿐 실행 순서가 아니다.

| 전달 상태 | 의미 |
| --- | --- |
| `ready` | 실행할 수 있는 입력 |
| `queued` | 현재 작업 뒤에 보낼 대기 입력 |
| `steer` | 현재 작업의 안전 경계에서 이어갈 입력 |
| `running` | run을 연결하여 실행 중 |
| `done` | 답·안내 또는 실패·정지로 처리됨 |
| `steered` | 추가 입력을 우선하여 현재 답·자동 작업을 내놓지 않음 |
| `cancelled` | 실행 전 대기 입력 취소 |

`mode`는 send(생략 포함)·queue·steer다. 진행 중 입력이 없으면 ready, 있으면 queue는 queued, steer는 steer이며 send는 충돌이다. 정지 뒤 queued 행만으로 composer를 점유하지 않는다. queue 수용만으로 정지한 대기열을 자동 재개하지 않고 send·steer·지금 보내기·질문 답으로 재개한다.

`request_id`는 불확실한 전송 결과를 같은 입력으로 확인하기 위한 키다. queue·steer·질문 답에는 필수이고 send에는 선택이다. 최초 수용 때 한 번 만든 `request_hash`는 chat, 정규화한 mode, 원문 text, 요청 model의 존재 여부·JSON 값, 입력별 `accepts_choices`, 순서 있는 첨부의 이름·MIME·bytes 해시를 담는다. 서버가 해석한 기본 model snapshot은 포함하지 않는다. 질문 답은 source와 질문 순서의 answers까지 포함한다. 같은 키·같은 최초 의도는 현재 행을 반환하고 다른 의도는 409다. queue edit 뒤에도 최초 hash를 바꾸지 않아 재전송이 수정 내용을 덮지 않는다. 이 조회는 등록·질문 상태와 새 모델 조회보다 먼저 한다.

실행 후보는 대화마다 다음 우선순위로 하나 고른다: 열린 run 연결 턴 → 결정 답 → steer → ready → queued FIFO → 자동 review/revise. 같은 순위는 id 순이다. `ClaimDesignQueue`는 writer 잠금 안에서 후보·version·run의 stage와 소유권을 다시 검사한다. 답을 이미 저장했어도 열린 run이 정리를 끝내기 전까지는 그 대화의 실행 자리를 차지한다.

claim 시 `previous_turn_id`를 대화의 마지막 설계 실행 턴으로 기록한다. review는 이 마지막 설계 턴을 갱신하지 않는다. review/revise·질문 답의 `source_turn_id`는 무엇에 대한 후속 입력인지 가리킨다. 이 연결은 실행·후속 입력의 출처를 남긴다. 일반 대화의 새 packet은 완료 턴을 id 순으로 읽고 이전 provider 대화를 복원하지 않는다. 새 일반 입력·질문 답을 claim하면 미완료 자동 review/revise를 steered로 끝내고 나중에 되살리지 않는다.

### 20.2 첨부와 모델 snapshot

첨부는 `text/plain`, `image/png`, `image/jpeg`만 저장한다. 세 provider가 공유하는 입력 경계로 제한해 같은 대화가 모델 선택에 따라 깨지지 않게 한다.

- 턴당 최대 다섯 개. 이름은 1–200 byte이며 `/`·`\`·NUL을 포함할 수 없다.
- text는 UTF-8, NUL 없음, 턴 합계 256 KiB 이하.
- 이미지는 개당 5 MiB 이하, `DetectContentType`과 MIME 일치, 이미지 설정 decode 성공, 가로·세로 각각 2,000 이하.
- 턴 첨부 총합 10 MiB 이하. 모든 검사 통과 뒤 턴과 첨부를 함께 저장한다.
- 첨부 오류는 `DesignAttachmentError{Reason}`로 돌려주고 콘솔은 `errors.As`로 400으로 매핑한다.

방의 `design_chats.model`은 provider·model·effort·service_tier·context_tokens 다섯 키 하나이며 fallback은 없다. 콘솔과 Telegram의 모델이 없는 방·새 방은 요청 시점 설정 디렉터리의 `design-model.json`에 기록된 마지막 명시 선택을 초기값으로 쓴다. 파일이 없거나 읽기·JSON 해석·현재 보일 모델 목록 및 effort·tier·창 검증에 실패하면 reviewer 역할 첫 항목을 쓴다. 기록된 값도 명시 선택과 같은 `designModel` 검사로 해석하며 창은 읽을 때 계산한다. 이미 모델이 있는 방은 이 초기값으로 덮지 않는다. 엔진의 모델 없는 방 자동 revise 초기값은 reviewer 첫 항목이다. 열을 더할 때 기존 방은 마지막 입력 snapshot으로 한 번 채우며 이후 설정 변경이 방 선택을 덮지 않는다. 모든 입력(전송·대기 수정·질문 답·Telegram·자동 revise)은 수용 transaction에서 방 모델을 snapshot한다. model 생략은 그 시점 방 선택, 명시 model은 입력과 방 선택을 함께 저장한다. reviewer run은 독립 reviewer 설정을 쓴다. snapshot 없는 입력은 오류로 끝내며 역할 설정으로 대체하지 않는다. 설계 대화 계약 `roles/designer/`는 유지한다. 초기 모델의 창은 콘솔·자동 revise 모두 보일 모델의 저장 능력·내장 창 규칙으로만 해석한다. 상세 읽기의 기본 모델 표시용 설정이나 초기 창을 해석하지 못하면 model을 null로 두고 저장 대화는 그대로 반환한다. 초기 모델 검증 오류는 전송·모델 저장 같은 입력 경계에서만 반환한다. 새 명시 선택은 현재 보일 모델 저장값으로 검증하고 request-id 비교는 원래 입력과 한다.

명시 고름 저장은 저장된 보일 모델 목록과 effort·tier 능력을 확인하고 provider에 묻지 않는다. 입력 수용은 같은 검증을 쓰되 reviewer 첫 항목으로 해석한 초기값의 provider·model·effort·tier와 정확히 같은 target도 받는다. 이 target은 목록 밖이어도 내장 창 규칙으로 해석할 수 있으므로, 화면이 시작값을 고정해 명시 전송해도 모델 생략 입력과 같은 값으로 수용한다. 창을 보냈으면 계산값과 같아야 하고 생략했으면 계산한다. 임의의 목록 밖 모델이나 reviewer와 다른 effort·tier는 이 경로로 허용하지 않으며, `/design/model`과 마지막 고름 파일 읽기는 보일 목록 검증을 그대로 지킨다. 미확인 능력을 지원 없음으로 간주하지 않으며 저장된 역할의 effort·tier도 유지한다. context 창은 보일 모델의 저장 능력을 카탈로그로 한 `ResolveContextTokens` 하나로 구한다. 역할 항목은 창을 갖지 않으며 설정 역할의 명시값을 섞지 않는다. 창을 모르면 설정 안내와 400, 위 reviewer 초기 target 이외의 저장 목록 밖 모델이나 계산값과 다른 `context_tokens`도 400이다. 입력별 선택과 실제 응답 모델을 따로 저장하여 fallback 응답을 선택 모델의 측정처럼 보이지 않게 한다.

### 20.3 설계자 실행과 수명

설계자는 예약 Task `theora-designer/designer`의 슬롯 밖 background 작업이다. 대화마다 `e.designers[chat]` job 하나이며 대화 간 동시 상한은 따로 없다. 한 대화는 한 번에 하나만 실행하고 다른 대화는 기다리지 않는다. 일반·revise·질문 답·compact는 stage `design`, review는 `design_review`다. attempt는 0, round는 그 stage의 run 수+1이다.

대화 kind와 무관하게 모든 일반 턴은 Role=designer, Design과 Assistant 정책을 함께 채운 한 실행 경로를 쓴다. worktree를 만들거나 정리하지 않는다. PC 파일 도구는 절대 경로와 승인·되돌림 정책을 쓰고 run 기본 cwd는 프로젝트 checkout이며 {tmp} 전개가 없다. 엔진 교체는 활성 설계 job을 읽기 worker로 세어 완료를 기다리고 대기 상한은 3분이다(§15).

설계 턴의 `MaxTotalTokens`·`MaxRunDuration`은 전역 `limits`를 그대로 쓴다. 창이 큰 모델은 컴팩션 전에 많이 읽으므로 설계 턴만 더 작은 누적 상한을 두지 않는다. CacheKey는 `design-chat:<chat>`다. reviewer run은 reviewer 설정·한도를 사용한다.

매 설계 턴은 MCP 자격 증명의 새 snapshot으로 연결을 열고 그 턴이 닫는다. 접속 상태는 `.theora/data/mcp-status.json`에 기록한다. 서버별 실패는 상태로 표시하며, 도구와 연결 수명은 §7을 따른다.

답·실패·정지는 `DesignTurnMeta{AnsweredModel, ContextUsed, ContextWindow}`를 해당 턴 결과와 같이 기록한다. 성공 답을 내기 전에 run result를 저장하며 최종 출력은 stop·steer를 다시 검사하는 writer 경계를 거친다.

| 종료 원인 | 저장 동작 |
| --- | --- |
| 정상 | 답과 측정을 저장하고 필요하면 후속 review를 같은 transaction에 만든다. |
| `interrupted` | 명시적인 정지가 우선한다. 그 밖의 run 연결 일반 턴은 다음 dispatch에서 끊긴 run의 기록된 대화를 Prior로 하는 새 run이 재시작 안내와 함께 이어 간다. 기록된 본 요청이 없으면 처음부터 실행한다. 결과가 기록된 도구는 다시 실행하지 않는다. 사슬에 감지 표시나 도구 호출이 기록돼 있으면 오염된 채 시작한다. 새 run의 `continued_from` note는 claim 전에 남긴다. 외부 행동이 없는 review·compact는 다시 실행한다. |
| 사용량 한도 `codex.ErrQuotaReached` | 입력 종류·중간 출력 유무와 무관하게 `사용량 부족 · <provider> / <model> · <MM-DD HH:mm> 리셋 · 한도가 풀리거나 모델을 바꾼 뒤 이어서 보내세요`로 `FailDesignTurn`한다. 리셋 시각은 오류의 `Quota.Windows` 중 사용률 100% 이상이고 미래인 창의 가장 이른 `ResetsAt`을 로컬 시각으로 쓰며, 해당 창이 없으면 리셋 절을 뺀다. 입력·카드 답을 그대로 남기고 재선발하지 않으며 같은 transaction에서 대기열을 멈춘다. 다음 새 입력이 대기열을 열고 대화를 잇는다. |
| `provider_unavailable`·`provider_rejected` | 일반 턴은 입력을 남기고 `PauseDesignQueue`, revise는 실패 답을 기록한다. 인증 거부는 엔진 인증 중단 처리도 따른다. |
| `budget_exhausted` | `이번 답이 limits의 토큰·시간 한도를 넘어 끊겼습니다. 저장된 초안은 남아 있습니다.`를 오류로 기록한다. |
| 그 밖의 실패 | `설계자가 답하지 못했습니다 (<failure>).`를 기록한다. |

이어 가기는 현재 `run_id`부터 `continued_from` note 사슬을 거슬러 본 요청이 기록된 가장 최근 run의 events를 `conversationFromEvents`로 읽는다(§4.7). 첫 요청 전에 다시 끊겨도 앞 run의 대화와 도구 결과를 잃지 않도록 연결 note를 claim 전에 저장한다. 본 요청이 사슬 전체에 없으면 새 packet으로 시작하고 연결 note는 남기지 않는다. 대화를 복원하지 못하면 중단 안내 오류로 닫는다. 대화가 있으면 새 packet 없이 Prior 뒤에 `# Restart` 안내를 붙이고 같은 요청을 끝낸다. 안내는 마지막 기록 뒤 도구가 실행되지 않았거나 실행됐지만 결과가 기록되지 않았을 수 있으므로 파일 쓰기·명령·초안 저장 전에 현재 상태를 확인하도록 한다. 이어 가기 횟수 상한은 없고 새 run마다 전역 limits를 적용하며 첫 요청의 입력 비용은 기존 Continued 규칙을 따른다.

오염은 Prior가 아닌 사슬 전체 events로 판정한다. `assistant_blocked`·`assistant_taint` 감지 표시가 있으면 오염된 채 시작하고 새 run에 `assistant_taint: "continued"` note를 남긴다. 감지 표시 없이 `reply`·`save_draft`·`update_card`·`skill` 밖의 `tool_call`만 있어도 보수적으로 오염된 채 시작하지만 note는 남기지 않아 다음 입력의 history 오염을 늘리지 않는다. run 안 압축으로 Prior에서 빠진 호출도 events에는 남으므로 이 판정에 포함된다.

실패해도 시작 때 연결한 run id와 이미 저장한 초안을 남긴다. `FailDesignTurn`으로 실패를 확정할 때도 대기열을 멈춘다. provider 장애나 실패 때문에 받아 둔 대기 입력까지 연속 실패시키지 않도록 하기 위해서다.

시작 시 `resetDesigner`는 미완료 PASS의 출처 행동을 확인한다. `review`는 등록 없이 PASS 답과 등록 준비 안내로 끝내고, `register`만 등록 run을 확인한다. 그 뒤 열린 design/design_review run을 interrupted로 끝낸다. run 연결 일반 턴은 이어 가고 review·compact는 재실행한다. run 연결 전 ready·queued 입력은 계속 처리한다. 대기열·run 연결 상태를 store에서 다시 읽어 dispatch하므로 메모리 job의 존재를 영속 실행 근거로 삼지 않는다. 턴이 완료되고 run을 닫은 job이 수거 전에 남아 있어도 대화를 지울 수 있다. 정지 검사 `designStopped`는 없는 대화(`sql.ErrNoRows`)나 사라진 턴을 `(false, nil)`로 건너뛰고 같은 tick의 완료 수거가 job을 제거한다. 다른 읽기 오류는 전파한다. dispatch 읽기 뒤 claim 전에 대화가 지워져 `linkDesigner`의 claim이 `sql.ErrNoRows`이면 후보 변경과 같이 새 run을 interrupted로 닫고 `(false, nil)`로 끝낸다. 다른 대화 job의 provider context는 취소하지 않는다.

### 20.4 packet과 대화 문맥

새 일반 입력은 새 packet 하나를 쓴다. 순서는 `# Chat` → `# Checkpoint`(있으면) → `# Conversation` → `# Draft` → `# Goals` → `# Memory` → `# Turn`이다. 새 입력은 이전 run의 tool 호출·결과·run checkpoint나 provider 대화를 잇지 않는다. 끊긴 같은 입력의 이어 가기는 §20.3을 따른다. 대화 checkpoint는 §20.11의 다섯 필드를 `## decisions`·`## open_findings`·`## blockers`·`## remaining_work`·`## notes` 목록으로 그린다. 입력 비용도 새 run의 한도에 포함한다.

- Chat은 id·제목·현재 시각이며 등록 전 문구를 붙이지 않는다.
- Conversation은 `compacted_at`이 비어 있는 id 순 완료 턴의 사용자 글·첨부 이름·답과 결정 카드의 질문·답이다. notice와 오류 문구는 표시용이므로 넣지 않는다. 답 없는 실패 입력은 `## 답하지 못한 메시지`에 글과 첨부를 다시 보내지 않았다는 개수 안내만 넣는다. 본문 예산은 39,900 rune이며 넘으면 §20.11의 자동 압축을 먼저 한다. 압축 실패에도 오래된 글을 말없이 버리지 않는다.
- Draft는 goal_id가 없는 초안을 id 순으로 `## <id> revision <n>` 아래 본문으로 넣고 없으면 `아직 없음`이다. Goals는 seq 최신 최대 40개와 Task 상태다.
- Memory는 전역 `.theora/assistant/memory/MEMORY.md` 색인과 Jev가 이번 요청에 필요하다고 고른 주제 본문이다. 색인은 항상 넣고 p≥0.7인 본문을 확률 내림차순으로 합계 12,000 rune까지 넣는다. 판정 비활성·실패·주제 없음에는 색인 8,000 rune만 넣으며 선택·fallback·note의 정본은 §12.9다.
- Turn은 이름(기본 비서)·현재 시각·대화 모드·지정 폴더·메모리 폴더·프로젝트 경로, `## Base: <HEAD 12자>, 미커밋 변경 <n>건`, `## Message`, 첨부, `## Finish`다. HEAD는 checkout에서 읽고 변경 건수는 git status --porcelain의 줄 수다. 조회 실패는 `확인 실패 (<이유>)`로 표시하고 턴을 막지 않는다. Finish는 바뀐 초안을 save_draft로 먼저 저장하고 reply 한 번으로 끝내도록 안내한다.
- 과거 첨부 본문은 별도의 Attachments 절에서만 제공하며 text 구분자는 본문과 충돌하지 않게 고른다. text 예산은 창 W와 본문 외 rest에 대해 `max(0, min(262144, W*3/10, W*27/25-rest))` rune이다. 실제 구분자 증가량도 전체 packet 예산에 센다. 최신 턴부터, 같은 턴은 첨부 id 순으로 파일 전체가 들어가는 것만 고르고 큰 파일이 작은 파일을 막지 않는다.
- 이미지는 최신 턴부터 합계 15 MiB·20개 안에서 고른다. 이번 입력은 가장 최신이며 wire 형식은 §8이다.
- 정책은 설정의 rules·detect_threshold와 대화의 mode·folders에 메모리 폴더를 더해 만든다. `checkpoint_tainted` 또는 문맥에 남은 run의 오염을 시작 오염으로 반영한다. 접힌 턴의 오염도 초기화 전까지 메모리 쓰기 승인 경계를 유지한다. 판정·승인·되돌림은 §12.6을 따른다.

### 20.5 초안·결정 카드·새 대화

대화·초안 작업은 사용자 결과 확인을 먼저 한다. 새 대화나 초안 없는 대화는 grill로 결과와 확인 방법을 정하고 `이 내용으로 설계하겠습니다.`로 동의를 묻는다. 일반 reply나 결정 카드로 물을 수 있으며, 다음 사용자 메시지·카드 답이 동의하면 같은 run에서 초안을 작성해 save_draft하고 `draft_action review`로 끝낸다. 결과를 보기 전에 초안 작성을 요청해도 이 확인을 먼저 한다. 저장된 초안의 §0 결과를 바꿀 때도 변경 결과를 보여 주고 동의 뒤 저장한다. 저장된 초안을 바꿔 저장했으면 `review`를 제안하되 사람이 명시적으로 등록을 요청한 턴이면 `register`를 제안한다. 초안 작성 동의는 등록 승인과 별개다.

초안은 `# <무엇을 무엇으로 한다> (<id>)` 제목(40자 이내), 결과 요약, `## 0. 결과`, `## 1. 부족한 것`, 설계, 하지 않는 것, Task 순서다. 부족한 것은 직접 확인한 파일:행 근거와 함께 번호를 붙이고 모든 항목을 Task나 제외 범위에 배정한다. Task는 한 구현 실행에 맞는 약 300줄 단위로 묶고 담당 부족한 것 번호를 적는다. 카드 summary는 결과 한 줄 200자 이내이며 Markdown·Goal 카드·Task spec을 맞춘다. 등록 시 엔진이 붙이는 전체 리뷰 Task는 초안에 넣지 않는다. 역할별 권한의 정본은 §12다.

`save_draft {design, goal}`은 goal 안의 `design` 키를 거부한다. 원본 JSON을 `ParseGoalSpec`으로 먼저 검사해 중복 키도 잡고, 별도의 design을 합친 카드를 다시 검사한다. 해당 대화의 살아 있는 pending 턴만 `SaveDesignTurnDraft`로 저장할 수 있다. 이미 정지·steer된 실행의 늦은 쓰기는 거부한다. 결과는 `saved revision <n>: <id> tasks <수> edges <수>`와 경고 줄이다. 같은 id의 초안이 다른 대화에 있거나 같은 Goal id가 등록돼 있거나 다른 Goal 의존 Task가 아직 없으면 경고한다. 현재 대화의 같은 초안 revision 갱신은 대화 간 충돌로 경고하지 않는다. 이를 자동 등록 권한으로 해석하지 않는다. 이전 턴의 파일 인용도 저장 전 현재 main 기준으로 다시 확인한다.

reply의 `draft_action`은 `{action:"review"|"register", revision, goal}`을 받는다. 해당 초안 id의 현재 revision과 맞지 않으면 제안을 제거하고 모델 답을 유지한 채 행동하지 않았다는 안내를 `notice`에 기록한다. 초안은 삭제하지 않고 id별 revision을 올린다. 두 행동 모두 다음 절의 독립 리뷰를 요청한다. `review`는 PASS에서 등록하지 않고 사람의 등록 요청을 기다리며, `register`는 사람이 명시적으로 등록을 요청했을 때만 제안하고 PASS 뒤 등록한다. 이미 Goal이 연결된 초안의 등록은 같은 Goal을 갱신한다.

결정 카드는 입력별 `accepts_choices`가 참인 설계자 reply에만 허용한다. reviewer에는 허용하지 않으며 draft_action과도 같이 내지 않는다. 선택지를 쓸 수 없는 클라이언트에는 평문 질문을 한다. 카드는 서로 독립인 질문 1~4개를 담고 질문마다 제목·설명(선택)·선택지·추천을 둔다. 제목과 선택지 label은 한 줄이며 앞뒤 공백을 두지 않는다. 정할 것이 여럿이면 평문으로 늘어놓지 않고 한 카드의 questions에 모두 담는다. 카드의 추천은 동의가 아니고 직접 입력을 항상 선택할 수 있다. 대기 중 카드는 질문별 카드를 세로로 쌓고 맨 위 미답 질문 하나만 선택지와 `직접 입력` 항목을 펼치며 나머지는 제목만 보인다. 답한 질문은 `✓ <제목>: <답>` 한 줄 카드로 접히고(마지막 질문도 포함) 누르면 다시 펼쳐 고칠 수 있다. 직접 입력은 카드 안 입력칸이 아니라 채팅 입력창을 쓰며, 그동안의 작성값은 보관하고 저장하지 않는다. 모두 답하면 `선택 보내기` 한 번으로 `/design/choice/answer`를 보낸다.

미답 카드가 있으면 일반 입력·초안 변경·자동 실행을 잠근다. 화면 작성값·첨부는 지우지 않는다. 질문 답은 현재 chat·source와 질문 순서와 같은 길이의 answers로 받으며, 각 답은 option_id·공백이 아닌 text·attachments 중 하나 이상을 담고 선택지에도 글·첨부를 덧붙일 수 있다. text를 주면 공백만일 수 없으며 모든 답의 원문 text 합은 32 KiB 이하다(선택지 label 길이는 세지 않는다). option_id는 해당 질문의 선택지에 있어야 한다. 최상위 text·attachments와 queue/steer는 받지 않는다. 답별 첨부는 질문 순서대로 턴 첨부로 이어 붙이고 §20.2의 검사·개수·크기 한도를 그대로 적용하며 위반은 `DesignAttachmentError`로 거부한다. 콘솔은 각 답의 첨부 개수를 `DesignAnswer.Files`로 넘기고 store는 음수나 첨부 수와 다른 합을 거부한다. 양수 source가 현재 미답 질문을 가리키지 않거나 다른 대화·기답이면 409다. writer 잠금 안에서 질문 소비·`kind=answer` 입력 생성·답 턴의 첨부 저장을 같은 transaction으로 처리하며 실패하면 모두 남지 않는다. 답 턴의 글은 질문마다 선택지만 있으면 `<제목>: <label>`, 덧붙인 글도 있으면 `<제목>: <label> — <글>`, 직접 입력이면 `<제목>: <글>` 줄을 이어 붙이며 머리말·질문 JSON을 붙이지 않는다. 첨부가 있으면 끝에 ` (첨부: <이름>, <이름>)`를 붙이고 첨부만 있는 답은 `<제목>: (첨부: <이름>)`다. 글 안의 줄바꿈은 `\n  `로 저장해 줄머리 경계와 섞이지 않게 한다. 요청 hash에는 답별 첨부 개수와 턴 첨부의 이름·MIME·bytes digest도 포함하므로 같은 request_id의 다른 첨부는 409이고 같은 요청의 재전송은 첨부를 중복 저장하지 않는다. 질문은 설계자 문맥에 이미 있으므로 사용자 답만 보통 대화로 잇는다. 답한 카드는 질문별 카드 없이 카드 하나에 질문 수만큼의 `✓ <제목>: <답>` 줄을 보이고 성공 계열 배경으로 접힌다. 그 줄들 뒤에 답 턴의 첨부 미리보기를 두고 카드 안 오른쪽 아래 `design-choice-meta`에 답 턴의 보낸 시각(`created_at`)·`결정 카드에 답함`·전달 상태를 이 순서로 둔다. 시각이 없는 턴은 시각만 생략한다. 전달 상태는 답 턴 id의 `data-delivery`로 갱신한다. 같은 답과 상태를 두 번 보이거나 카드 밖 대화 간격이 그 사이에 끼지 않도록 답 턴은 사용자 영역 전체를 그리지 않으며, 날짜 구분선과 설계자 답 영역은 유지한다. 답 글은 접힌 카드의 `✓` 줄로만 보인다. 답도 없고 대기 중도 아닌 카드는 질문 제목만 보인다. 질문 제목 경계를 찾지 못하는 옛 형식 답은 글 전체를 `✓` 한 줄로 보인다. 이 답은 높은 우선순위의 문맥 입력일 뿐 등록 확인 권한이 아니다. answer 턴은 `draft_action review`만 허용하고 `register`는 거부한다. 이미 수용된 답의 request-id 재조회는 writer 잠금을 얻은 뒤 수명·미답 질문 검사보다 먼저 처리한다.

주제가 다르면 설계자는 option id `new-chat`이 든 결정 카드로 한 번 묻고 거절하면 같은 대화에서 계속한다. new-chat 답은 writer transaction 안에서 원인 사용자 턴의 글·첨부를 새 대화의 ready 입력으로 복사한다. 제목은 사용자 글 첫 줄 60 rune이고 mode·folders는 원래 대화를 따른다. 원래 대화의 answer 턴은 `새 대화 <id>로 옮겼습니다` 답과 done delivery로 닫으며 request-id 재요청은 새 대화를 중복 생성하지 않는다. 답 턴에 덧붙인 첨부는 원래 대화의 답 턴에 남는다. 다른 선택은 보통 answer 입력이다.

### 20.6 독립 리뷰와 등록

유효한 review·register 제안이면 설계자 답과 별도로 `notice`에 리뷰 시작 안내를 기록하고 `AnswerDesignTurnThen` 한 transaction으로 review 턴을 만든다. review 안내는 `r<n> 설계 리뷰를 시작합니다. PASS하면 지적 대응을 보이고 등록 요청을 기다립니다.`다. 같은 초안 id·revision이 이미 changes_requested인데 바뀌지 않았다면 새 리뷰를 만들지 않고 지적 반영이나 결정을 요청하는 안내를 `notice`에 기록한다.

review는 자기 `source_turn_id`가 가리키는 일반·revise 턴의 review·register 제안 또는 결정 카드 answer 턴의 review 제안을 직접 검사한다. 제안한 id의 저장 revision과 다르면 `리뷰할 초안 r<n>이 지금 초안과 달라 리뷰하지 않았습니다.`로 끝낸다. 최신처럼 보이는 다른 턴의 제안을 찾아 대체하지 않는다.

등록 준비는 그 대화·초안 id의 최신 `design_review` 결과가 현재 revision의 PASS이고 그 review 턴이 `delivery='done'`·오류 없음으로 끝났으며, 그 revision으로 등록되지 않은 동안이다. 끝나지 않은 PASS·steered 턴·최신 지적·판본 변경은 준비가 아니다. 등록 판본은 `registered_run` 결과의 revision으로 읽고 결과를 읽을 수 없으면 추정하지 않고 그 초안의 준비·등록 판정을 오류로 돌려준다.

register 제안이 등록 준비인 판본이면 reviewer를 부르지 않는다. `r<n>은 리뷰 PASS한 판본이라 다시 리뷰하지 않고 등록합니다.`로 안내하고, 기존 PASS의 Review와 원본 run id(`reused`)를 현재 `design_review` 결과에 기록한다. 사용량은 0이며 이후의 정지·steer·대기 입력·출처 제안·판본 검사는 아래 리뷰 턴 등록 경로 그대로다. 준비가 아니면 reviewer 역할·계약으로 같은 대화 job에서 worktree를 만들지 않고 `design_review` run을 실행한다. 읽기 도구의 상대 경로 기준은 프로젝트 checkout으로 명시하여 엔진 프로세스의 현재 디렉터리와 무관하게 같은 프로젝트를 읽는다. packet은 `# Design review` → `# Design` → `# Goal card` → `# Open tasks` → `# User messages` → `# Designer reply` → `# Prior findings`다. User messages의 `kind=answer` 턴은 저장된 답 글만 싣고 질문 제목 접두를 붙이지 않는다. 답 글 자체가 질문마다 `<제목>: <답>` 줄을 담기 때문이다. Designer reply에는 출처 턴의 모델 답만 쓰며 안내는 넣지 않는다. 같은 초안 id의 직전 changes_requested findings만 PriorFindings로 전달한다. 다른 초안이 같은 revision 번호여도 리뷰를 막거나 지적을 섞지 않는다. 결과에는 초안 id와 revision을 기록한다. 결과를 run에 먼저 저장한 뒤 다음을 처리한다.

- changes_requested: revision·blocking/minor 수·요약·지적을 답으로 저장하고 revise 턴을 같은 transaction에 만든다. revise는 리뷰 결과를 문맥으로 받되 다른 일반 턴과 같이 새 packet으로 시작한다. `# Review findings` 다음 줄에 `반영한 판본은 draft_action <행동>으로 다시 제안한다.`를 넣어 출처의 review·register 행동을 수정 뒤에도 유지한다.
- PASS: 답은 `설계 리뷰 r<n>: PASS. <요약>` 뒤에 빈 줄과 지적 대응표를 붙인다. `review` 출처는 `AnswerDesignTurn`으로 PASS 답과 `r<n>은 등록 준비가 됐습니다. 등록 요청 전에는 등록하지 않습니다.` 안내를 기록하고 멈춘다. Goal을 쓰거나 초안의 Goal 연결을 바꾸지 않는다. `register` 출처만 등록 입장을 재검사한 뒤 아래 경로를 실행한다.
- interrupted: 결과 없는 review를 남겨 재시작 뒤 처리한다.
- 한도 초과: `리뷰가 한도를 넘어 끊겼습니다. 다시 등록을 요청하면 리뷰를 새로 합니다.`로 실패한다. 그 밖의 reviewer 실패는 `리뷰어가 답하지 못했습니다 (<failure>).`다.

PASS 대응표는 모델을 부르지 않고 같은 대화·초안 id의 저장된 review run 결과를 턴 순서대로 모아 만든다. 재사용 결과(`reused`)는 리뷰 라운드가 아니다. 직전 PASS 다음부터 이번 PASS까지의 모든 지적을 `지적 | 심각도 | 내용 | 대응 | 결과` 열로 보이며 지적은 `r<판본>-<번호>`, 내용은 summary다. 대응은 다음 라운드에서 해당 번호를 판정한 prior.reason이고, prior가 없으면 `다음 리뷰가 판정하지 않음`이다. 결과는 resolved prior면 `해결`이다(해결은 원인이 닫힌 것뿐이다, §12.4). unresolved는 다음 라운드의 reraises를 찾아 `미해결 (r<판본>-<번호> 재지적)`으로 잇고 PASS 라운드의 minor는 `미해결 (PASS minor)`다. 셀의 `|`는 `\|`로, CRLF·LF·CR 줄바꿈은 공백 하나로 바꿔 표의 열을 지킨다. 지적이 없으면 표 대신 `지적 없이 PASS`다. 정상 종료·등록·재시작 모두 같은 답 생성 경로를 쓴다. 이 표는 모델 리뷰 내용을 정리한 결과이므로 answer에 두고 등록 준비·성공·실패 안내는 notice로 분리한다.

리뷰↔수정 반복 횟수에는 별도 상한이 없다. review 요청의 PASS, register 요청의 등록 완료, 사용자의 새 입력·대화 삭제, 정지, 수정 없는 같은 revision 재요청, 실행 실패·예산 한도 등의 경계에서 자동 진행을 끝내거나 멈춘다. 같은 지적을 새 리뷰처럼 반복하지 않는다.

register 출처의 PASS 뒤 `BeginDesignReviewRegistration`은 다른 입력 수용과 같은 writer 권한 안에서 stop·미답 카드·대기 입력·pending review·출처 제안을 검사한다. 등록 출처는 일반·revise 턴의 register 제안만 허용한다. 대기 입력이 있으면 review를 steered로 끝내고 등록하지 않는다. 같은 transaction에서 `design_drafts`의 해당 id·revision을 대조하며 다르면 `ErrDesignDraftChanged`로 거부하고 다시 요청할 안내를 남긴다. 초안의 goal_id가 없으면 AddGoalTx로 추가하고 있으면 전체 Goal JSON인 카드를 patch로 바꿔 UpdateGoalTx(by="designer")로 갱신한다. 카드의 Goal 필드는 `goal`, 저장된 Task의 title·spec·touches·allowed·brief는 `update`, 카드 deps 중 저장에 없는 것만 `add_deps`, 새 Task는 `add`로 보낸다. 카드에서 빠진 저장 Task는 자동 goal-review를 포함해 그대로 남고, 카드에 없는 기존 dep도 삭제로 해석하지 않고 유지한다. 성공하면 같은 transaction에서 초안 goal_id·registered_at·registered_run(이 리뷰 run id)을 기록한다. 같은 판본의 중복 등록은 §5.1의 `design_draft_register_once` 트리거 하나가 막는다. 트리거 abort는 Goal 쓰기까지 rollback하고 `ErrDesignAlreadyRegistered`로 돌려준다. 엔진은 PASS 답과 `r<n>은 이미 등록했습니다 (Goal <id>).` 안내로 끝내며 issue 동기화를 하지 않는다. UpdateGoalTx의 goal_completed·review_started·deps_changed 등 거부는 transaction 전체를 되돌리고 사유를 notice에 남긴다.

Goal transaction 뒤 엔진은 Deps.RegisterGoal을 취소와 독립된 5분 context로 한 번 부른다. 이 callback은 저장된 Goal의 issue가 없으면 생성하고 있으면 현재 본문·checklist만 편집하며 Goal을 쓰지 않는다. 실패나 경고는 Goal을 되돌리지 않고 notice에 사유와 `theora goal issue <goal>` 재동기화 안내를 남긴다. 이 명령도 issue가 있으면 현재 등록본으로 편집한다. CLI goal add의 issue 생성 순서·재시도 정책은 그대로다. callback이 없는 엔진도 로컬 Goal 등록은 완료한다.

FinishDesignReviewRegistration은 답·notice와 terminal delivery만 저장하고 등록 중 들어온 다른 입력을 실패시키지 않는다. 답은 PASS 요약과 지적 대응표이며, 재사용했으면 `설계 리뷰 r<n>: PASS (run <id> 재사용).`로 원래 PASS 답의 표를 다시 붙이지 않는다. 성공 안내에는 Goal 링크가 있다. 정지가 Goal 커밋 뒤 들어와도 결과를 숨기지 않는다. 대화는 계속 입력을 받고 다른 초안도 독립적으로 등록할 수 있다.

재시작 시 이미 PASS인 미완료 review를 다시 리뷰하거나 자동 등록하지 않는다. 출처 행동이 review면 PASS 답과 등록 준비 안내로 끝내며 등록 확인·등록 실패 안내는 하지 않는다. register 출처만 해당 초안의 등록 판본이 그 PASS의 revision과 같으면 `Goal <id> 등록을 재시작 뒤 확인했습니다.`로 성공을 확인하고, 다르면 등록하지 않은 것으로 보고 다시 요청하도록 notice에 기록한다. 콘솔이 먼저 같은 판본을 등록한 경우에도 성공이며 run id가 다르다는 이유로 실패 안내를 남기지 않는다. PASS 저장 뒤 Goal 쓰기 전에 끊긴 경우와 Goal transaction 뒤 끊긴 경우를 구별하며, 내용이 같은 다른 Goal을 성공으로 간주하지 않는다. PASS 답은 정상 review 종료·등록 경로·재시작 경로가 `designPassAnswer` 하나로 만든다.

콘솔의 `RegisterReadyDesign`은 writer transaction에서 같은 준비 판정을 반복하고 대화의 `registering_turn_id`가 있으면 거부한다. 준비가 아니면 `ErrDesignNotReady`, 요청 revision이 다르면 `ErrDesignDraftChanged`다. 준비 판정·Goal 쓰기·초안 연결은 하나의 transaction이며 끝난 PASS run을 `registered_run`으로 기록한다. 같은 transaction에서 그 PASS 리뷰 턴(`kind='review'`·같은 PASS run)의 `notice`를 대화 등록이 남기는 성공 안내 `Goal <id>를 등록했습니다. [Goal 확인](/projects).`로 바꾼다. 턴은 제자리에 남고 답·`unread`·`delivery`는 바뀌지 않으므로, 이미 등록 준비 안내가 있던 턴이 다시 미읽음이 되지 않는다. 등록이 거부·rollback되면 안내도 그대로다. 모델은 호출하지 않는다. commit 뒤 issue 동기화 실패는 Goal을 되돌리지 않고 warning과 `theora goal issue <goal>` 안내를 반환하며 엔진을 깨운다. 설계 발행과 Task admission은 다음 엔진 tick이 §4.3-1에 따라 수행한다.

### 20.7 끼어들기와 정지

steer는 provider 호출을 강제로 끊는 동작이 아니다. `ChatBoundary`는 새 본 요청 전·compaction 뒤·도구 실행 경계에서 `DesignSteerPending`을 확인한다. 이미 실행 중인 도구는 끝나게 하고 같은 배치의 나머지 도구·다음 모델 요청은 시작하지 않는다. 새 입력 본문을 기존 실행에 몰래 주입하지 않고 다음 턴으로 넘긴다. save_draft·최종 답·결정 저장·review 등록 transaction도 이 판정을 반복해 경계 통과 직후의 경합을 막는다. 일반 설계 턴의 steer 또는 review 중 대기 입력은 기존 출력을 빈 답과 steered result로 바꾸고 `notice`에 `추가 지시를 반영해 이어서 진행합니다.`를 기록하며 카드·자동 후속을 내놓지 않는다.

`POST /design/stop`은 chat·turn을 지정하여 미완료 턴에 정지 오류·시각을 영속화하고 queue_paused를 설정한다. 미소비 steer는 queued로 돌린다. 이것은 provider 취소가 끝났다는 응답이 아니라 정지 의도가 저장됐다는 응답이다. 엔진은 실행 모드가 정지여도 표식 턴 job의 provider context만 cancel한다. claim 경쟁에서 진 run은 interrupted로 닫는다.

늦은 reply/save는 stop 표식을 덮지 못한다. `FinishStoppedDesignTurn`은 시작 run 연결과 유효한 마지막 측정만 보완한다. 열린 run 정리가 남으면 API의 `stopping`이 참이고 화면 상태 줄의 정지 버튼은 비활성 `생성 정리 중`으로 바뀐다. 다음 입력을 store에 수용하더라도 같은 대화의 run은 정리 뒤에 시작한다.

### 20.8 진행 표시와 스트림

각 턴의 진행 줄은 기본 접힘이다. 응답 중에는 `생각 중 · <경과>`와 최신 진행 설명의 끝 공백을 자른 마지막 줄(없으면 도구 진행 문구)을 보이며, 이 설명은 한 줄 말줄임으로 표시한다. 펼치면 공통 `drawLogRun`으로 작업 기록을 그린다. 이어 간 턴은 `continued_from` 사슬의 앞 run 기록을 먼저 보인다. 끝난 앞 run들은 최초 읽기 때 한 번만 읽고, 이후 push와 `after` cursor는 현재 run에만 적용한다. 끝나면 `<n분 m초> 동안 작업`, 오류면 `작업 기록`이다. run 전에는 `시작하는 중`, 엔진이 꺼져 있으면 켜야 답한다는 안내를 한다. 경과 시각은 화면의 1초 타이머이며 로그 갱신 주기가 아니다.

진행 문구는 model_request 때 `모델 응답을 기다리는 중`, read_file·list_dir·search는 파일 읽기·폴더 보기·검색과 경로 앞 60자, save_draft는 `초안을 저장하는 중`, reply는 `답을 정리하는 중`, 나머지는 `<도구> 실행 중`이다. 도구 결과 뒤 남은 도구가 없으면 모델 대기로 돌아간다.

최초·재연결 및 숨긴 탭 복귀·수동 새로고침의 보충은 `GET /api/log/theora-designer/designer?run=<run>&after=<seq>`를 대화의 출처로 보내고 이후 로그는 같은 출처의 콘솔 push를 받는다. 복귀·새로고침은 시작 출처와 열린 Task 또는 설계 대화의 출처를 함께 무효화하므로 외부 대화도 이미 읽은 cursor 뒤의 로그를 보충한다. 숨긴 동안 run이 끝나도 같은 progress 기록을 보충하며, 로그 적용은 상세 그리기 세대가 아니라 현재 대화·출처·progress 인스턴스로 검사해 겹친 상세 읽기가 보충을 버리지 않게 한다. `drawLogRun`은 호출자가 가진 cursor를 최대 seq 반환값으로 갱신하며 전역 after를 바꾸지 않는다. 최초 보충이 끝나기 전의 push는 보관했다가 전체 snapshot과 seq 순으로 합쳐 중복 없이 그린다. 앞 run 조회가 실패해도 현재 run의 앞 기록을 건너뛰거나 도구 결과의 짝을 잃지 않기 위해서다. 턴별 progress node·펼침 상태·로그 스크롤은 Map에 유지한다. 작업 기록 상자는 처음 펼치면 맨 위에서 시작하고 펼친 뒤의 첫 채움도 맨 위이며, 상자 하단 40px 안이면 새 기록을 따라가고 그 밖에서는 scrollTop을 그대로 둔다. 접으면 따라가기 여부와 scrollTop을 기억하고 다시 펼칠 때 그 상태로 돌아간다. checkpoint 요청을 실제 사용자 입력 적용으로 세지 않고 본 model_request를 확인한 뒤에만 적용됨을 표시한다.

`design_stream`은 설계자 본 요청의 표시용 observer다. model item·usage·저장 답을 만들지 않는다. request·attempt·item·kind·op·text와 begin의 provider/model을 note로 남긴다. 일반 commentary·생각 요약·첫 reply 후보의 text만 내고 서명·redacted_thinking·암호화 reasoning·도구 인자 원문은 내지 않는다. 생각 요약은 commentary로 기록하고 같은 항목의 요약 문단(Part)이 바뀌면 빈 줄로 잇는다. reply JSON의 text prefix를 안전하게 읽고 항목당 미리보기는 256 KiB로 제한한다. 정상 표시 종료는 end, 손상·무효화·재시도·방향 변경은 reset으로 처리한다. 끝난 진행 설명은 같은 run 안의 다음 요청과 run 종료에도 reset하지 않는다. 끝나지 않은 항목과 reply 후보는 요청·run 경계에서 지우고, 실패·미완료 응답이나 reply 인자 검증 실패는 그 응답의 끝난 진행 설명까지 모두 reset한다. append는 최초 또는 4,096 byte 증가·100ms 경과·한도 도달 같은 경계로 묶어 저장 부하를 줄인다. 이 note의 저장에는 취소와 독립된 제한 context를 사용한다.

SSE `/api/design/stream/<chat>?turn=<turn>&run=<run>[&after=<seq>][&project=<id>]`는 요청 출처의 DB에서 지정 chat·turn·run 소유권과 cursor를 검증하고 같은 출처의 변경 신호를 구독한다. 외부 DB도 기존 출처별 읽기 전용 연결로 열며 시작 프로젝트의 변경을 대신 구독하지 않는다. 최초 snapshot, 이후 update, 실행이 끝나면 저장 상태의 terminal을 보낸다. `Last-Event-ID`도 cursor로 사용한다. DB 변경 신호를 구독하여 읽고 30초 keepalive는 전송 연결 유지에만 쓴다. 스트림 읽기는 상태 변경·자동 등록을 하지 않는다.

화면은 seq로 중복·오래된 조각을 버리고 request·attempt·item으로 항목을 구별한다. 진행 설명은 본문 실시간 영역이 아니라 작업 기록 안에 항목별 문단으로 첫 seq 순서대로 보이며 도구·모델 행과 함께 남는다. append는 같은 문단에 붙이고 begin은 글을 바꾸며 reset은 해당 항목만 지운다. truncated는 문단 끝에 `미리보기 한도 도달`을 붙이고 end는 표시를 바꾸지 않는다. 문단은 라벨 없이 작은 들여쓰기와 보조 글자색으로 구별하며 HTML·Markdown이 아닌 text로 표시한다. 저장된 공백은 뒤 append를 위해 유지하고 표시할 때만 끝 공백을 자른다. 끝난 진행 설명은 다음 요청과 run 종료·새로고침 뒤에도 작업 기록에 남는다. 머리줄은 최신 commentary가 reset되면 남은 마지막 commentary로 돌아간다. 실시간 영역에는 `답변 작성 중 · 미확정` 라벨을 가진 답 후보만 흐른다. 도구 상태는 작업 기록에서 본다. 미완성 Markdown은 text로 표시하고 저장 답만 Markdown renderer로 보낸다. 연결 실패는 마지막 표시를 유지하며 재접속 안내를 한다. provider의 완성 이벤트는 답 확정 근거가 아니다. terminal·정지·steered·결정 카드 등의 경계에서 스트림을 닫고 상세 GET의 저장 답으로 바꾼다. terminal에는 입력 수용·usage 상태가 전부 없으므로 상세 GET이 실패하면 직전 전체 상태를 유지하고 오류를 보인다.

### 20.9 화면·작성값·읽기 위치

대화 목록은 시작 프로젝트와 등록된 모든 프로젝트의 대화를 프로젝트별 접힘 그룹으로 보인다. 서버가 준 수정 시각 내림차순 대화 목록에서 프로젝트가 처음 나온 순서로 그룹을 놓고, 각 그룹 안에서도 그 순서를 유지한다. 그 뒤에는 `projects` 응답 순서로 대화 없는 프로젝트를 머리와 +만 있는 그룹으로 놓는다. 조회에 실패한 프로젝트는 그룹 없이 오류 표시에만 나온다. 머리에는 chevron과 프로젝트 이름을 담은 접기 버튼(`aria-expanded`)과 `<프로젝트 이름> 새 대화` 접근 이름·툴팁을 가진 + 아이콘 버튼을 둔다. 목록 맨 위에는 별도 새 대화 버튼을 두지 않는다. 목록 응답이 partial이면 목록 안에 일부 조회 실패와 registry 오류·출처별 이름 및 오류를 표시하고 읽힌 대화는 계속 보인다. 그룹이 하나도 없을 때만 빈 안내를 쓰며 partial이면 `불러온 대화가 없습니다.`, 아니면 `아직 대화가 없습니다.`로 구별한다. 성공한 목록 응답은 오류 표시를 제거한다.

펼친 그룹은 최근 대화 5개를 먼저 보이되, 현재 열린 `(source,chat)`, `pending`, `unread_answers+unread_errors>0`인 대화는 범위 밖이어도 원래 순서로 보인다. 이미 읽은 마지막 턴의 `error`만으로는 예외가 아니며, 범위 밖 대화의 미읽음 수가 0이 되고 열린 대화·답하는 중에도 해당하지 않으면 다음 목록 갱신에서 다시 숨는다. 숨은 대화가 있으면 그룹 끝의 `더 보기`가 보이는 범위를 5개씩 늘리고, 숨은 대화가 없어지면 사라진다. 늘어난 범위가 이미 보이던 예외 행뿐이어도 범위는 5개 늘어난다. 범위는 프로젝트별 페이지 메모리에 두어 목록 갱신·대화 이동·접고 펴기에는 남고 새 컨트롤러에서는 5개로 돌아간다.

처음에는 모두 펼침이며 접으면 머리만 남고 행과 `더 보기`는 숨는다. 접힌 프로젝트 id는 localStorage `theora.design.folded`의 JSON 문자열 배열로 기억해 새로고침·새 탭에서도 유지한다. 컨트롤러 생성 때 한 번 읽고, JSON 오류·문자열 배열이 아닌 값·읽기 예외는 모두 펼침으로 본다. 머리를 누를 때마다 집합 전체를 저장하고, 쓰기 예외는 오류 표시 없이 페이지 안 상태만 유지한다. 목록에 잠시 없는 id도 지우지 않아 부분 조회 실패로 접힘을 잃지 않는다. 접기와 `더 보기`는 목록을 다시 요청하지 않고 마지막 응답과 현재 열린 대화로 목록 칸만 바꾸며 대화·초안·작성값·스크롤과 좁은 화면의 열린 패널은 유지한다. 접기 뒤 포커스는 새 DOM의 같은 머리 버튼, `더 보기` 뒤에는 새로 보인 첫 대화 링크로 옮기고 새 행이 없으면 같은 그룹의 새 `더 보기`에 둔다. 포커스 이동은 `preventScroll`을 쓴다. 그룹 +는 `/design?source=<프로젝트>`로 이동해 그 프로젝트가 선택된 새 대화를 연다(출처 없는 그룹은 `/design`). 목록의 포커스 대체 대상은 열린 대화 링크, 없으면 첫 그룹 머리 버튼이다.

대화 주소의 `source`는 대화의 출처이고 보드 필터 `project`와 별개다. 새 대화는 프로젝트 선택을 제공하며, 그룹 +의 출처가 없는 직접 진입에서는 기본값이 보드 필터이고 `전체`이면 명시 선택이 필요하다. 첫 전송과 이후 입력·읽음·등록·설정·정지·첨부·로그 조회는 대화의 출처로 간다. 설계자 실행과 대기 입력은 그 프로젝트 엔진이 맡는다. 기존 대화의 정체성과 작성값 소유자는 `(project,chat)`이며, IndexedDB의 시작 프로젝트 작성값은 숫자 chat 키를 유지하고 외부 출처는 `project:chat` 문자열 키를 쓴다. 같은 id의 다른 프로젝트로 이동해도 기존 대화의 작성값·첨부·stream·정지 대기·늦은 응답을 섞지 않는다. 새 대화(chat 0)의 작성값은 프로젝트 미선택을 포함해 출처와 관계없이 숫자 키 `0` 하나에 보관한다. 아직 어느 프로젝트에도 속하지 않은 글에서 프로젝트는 보낼 곳일 뿐이므로, 새 대화에서 프로젝트 선택이나 그룹 +로 다른 출처의 새 대화로 옮겨도 메모리의 글·첨부(`files`)·모델·추론·Fast·`modelDirty`를 그대로 잇고 설정을 다시 읽지 않는다. 입력부를 다시 만들거나 첨부 처리·모델 저장이 진행 중이어도 같은 작성값을 유지한다. 새 대화 수용 뒤에는 보낸 내용만 키 0에서 비우고 새 대화 id의 키로 남은 작성값을 옮긴다. 첫 전송을 기다리는 동안 프로젝트를 바꿨어도 수용한 대화 id와 그 요청의 출처를 함께 채택하므로 다른 프로젝트의 같은 id로 이동하지 않는다. 별도 출처의 새 대화 키인 `<project>:0`·`:0`에 남아 있는 작성값은 옮기거나 지우지 않는다.

큰 화면은 대화 목록·대화·초안 세 칸이다. 좁은 화면에서는 본문·목록·초안 중 하나만 조작할 수 있고, 나머지 둘은 문서에 남기되 숨김·inert 상태로 포커스와 입력을 받지 않는다. 본문 머리의 목록 열기로 전체 폭 세로 목록을 열고, 목록의 뒤로 또는 실제 대화·그룹 머리의 + 선택으로 본문에 돌아오며, 초안은 머리의 토글로 열고 토글로 돌아온다. 선택이 지금 열린 대화·새 대화를 가리키면 본문과 입력부를 그대로 두고 패널만 본문으로 돌리며, 그 밖의 갱신(SSE·변경 알림 재그리기)은 열린 패널을 바꾸지 않는다. 목록·초안을 열고 돌아와도 대화 DOM·작성 text·Blob·선택 범위는 그대로이고 목록은 열기 전 위치로 돌아가며, 포커스 이동이 목록을 스크롤해 그 위치를 덮지 않는다. 본문이 실제로 노출되기 전에는 읽던 위치를 재지 않고 마지막 위치를 유지하므로, 목록에서 지금 대화를 다시 골라도 읽던 메시지가 남는다. 돌아온 포커스는 연 트리거나 대화 입력으로 가고 숨은 요소로 가지 않는다. 좁은 화면에서의 열기·닫기는 `theora.design.draft` 같은 화면 간 선택을 바꾸지 않으며, 폭만 바뀌어도 다시 읽거나 /design/read를 보내지 않는다. 넓은 화면의 초안 열림 선택은 `theora.design.draft` localStorage로 유지한다. GET은 주소·화면 serial과 대화 컨트롤러의 그리기 세대를 함께 검사하여, 알림 출처가 달라도 같은 화면의 마지막 시작 요청만 결과·오류를 적용한다. 이전 요청의 늦은 성공이나 실패가 최신 답·초안·입력 상태를 덮지 않도록 하는 경계다. 전환 실패는 기존 오류로 알리며, 본문과 입력부가 비어 있는 동안에는 목록을 남기고 그 안의 대화·그룹 머리의 +를 다시 고를 수 있게 한다. 초안 칸은 열린 초안 목록과 선택한 초안의 설계 Markdown·Task 표·JSON·JSON 복사를 제공한다. 목록은 goal_id가 없거나 `ready`인 초안이며 등록된 초안도 새 판본이 PASS하면 다시 보인다. 표시와 복사는 같은 선택을 쓰며 등록되어 준비가 풀린 초안은 열린 목록과 선택에서 제외한다. 선택 초안이 등록 준비이면 JSON 복사 옆에 `등록` 버튼을 두고 chat·goal(초안 id)·revision으로 `/design/register`를 호출한다. 성공하면 다시 읽고 `Goal <id>를 등록했습니다.` 토스트에 warning을 덧붙이며 실패는 기존 오류 표시로 알린다. 받은편지함의 `설계 등록` 카드에서도 같은 판본을 바로 등록할 수 있고 카드 본문은 대화로 이동한다(§19.2). 두 버튼 경로 모두 모델을 부르지 않는다. `design_drafts` 변경 알림도 열린 대화 상세를 다시 읽게 하므로 다른 창의 저장·등록 뒤에도 준비 버튼과 목록이 최신 판본을 따른다. 목록과 대화 제목은 저장 제목/`새 대화`를 쓰고 Telegram에는 배지를 붙인다. 등록된 초안의 Goal 링크는 대화 머리에 보이며 등록 뒤에도 입력부를 유지한다. 같은 대화에서 초안의 revision을 올려 다시 리뷰·등록하면 Goal을 갱신한다. 설계 화면 안에서 새 대화·목록 링크·뒤로/앞으로 가기로 대화를 옮기면 목록과 초안 토글은 같은 노드로 두고 목록의 세로·가로 스크롤을 유지한다. 읽기가 끝나고 최신 그리기임을 확인한 뒤 대화·초안 두 칸만 새 내용과 입력부로 바꾸고 목록 강조·배지를 갱신한다. 읽는 동안 이전 대화와 입력부는 이전 대화 대상으로 남는다. 새 초안 본문은 맨 위에서 시작하며 초안 열림 선택과 탭은 유지한다. 전환 읽기가 실패하면 읽기 관찰과 editor를 해제하고 대화·초안 칸을 비우며 대화 id를 초기화해 같은 대상 재시도에도 입력부를 새로 만든다. 목록은 남기고 기존 오류 표시로 알린다. 오래된 읽기는 화면을 바꾸지 않는다. 다른 화면에서 들어오면 세 칸을 새로 그린다. 목록 깜빡임과 탐색 위치 초기화를 막기 위한 경계다. 모양·치수는 [UI 디자인 표준](../ui-design-standard.md)을 따른다.

목록 행은 제목 → Telegram이면 `Telegram` 배지 → 상태 아이콘 → 숫자 배지 순이며 프로젝트 이름과 날짜·갱신 시각은 그리지 않는다. 응답 중이면 회전하는 `spinner` 하나, 응답 중이 아니고 마지막 턴이 오류이면 `triangle` 하나를 쓴다. 둘 다 아니면 상태 아이콘이 없다. 아이콘은 `role="img"`와 `aria-label`·`title`의 `답하는 중`/`오류`로 상태를 알리고, 글자 상태 배지는 두지 않는다. 움직임 줄이기에서는 회전을 멈춘다. 모양과 접근 이름을 함께 써 색만으로 구별하지 않는다.

열지 않은 대화의 숫자 배지는 `unread_answers+unread_errors` 합 하나이며 글자는 숫자뿐이고, `role="img"`와 접근 이름 `읽지 않은 답 N개`를 갖는다. 0인 대화와 지금 열린 `(source,chat)`에는 그리지 않지만 다른 출처의 같은 번호 대화에는 남긴다. 목록과 상세를 한 번에 읽으므로, 열린 대화에서 개수를 먼저 그리면 읽음 저장 전에 배지가 깜빡이기 때문이다. Telegram 대화는 Telegram으로 이미 답을 받았으므로 늘 0이고 `Telegram` 배지는 유지한다.

펼친·접힌 사이드바와 아래 탐색 줄의 `대화`에도 숫자 배지를 둔다. 값은 §18.3의 모든 읽을 수 있는 출처 `design_unread` 합에서 지금 대화 화면에 열린 `(source,chat)`의 값만 뺀 수다. 어느 화면에서든 출처별 push와 탐색으로 갱신한다. 0이면 배지를 숨기고 링크의 `aria-label`을 지우며, 양수이면 링크 이름은 `대화 · 읽지 않은 답 N개`다. 아래 탐색 줄이 편집 중 메뉴로 옮겨져도 같은 노드의 숫자를 유지한다. 숫자 배지와 상태 아이콘의 모양은 UI 표준 §5.3·§7을 따른다.

읽음은 그리기가 아니라 **사람이 본 탭**이 정한다. 대화를 그린 뒤 미읽음 턴 id를 모아 `POST /design/read`를 보내며, 보내기 직전에 탭이 보이는지(`document.hidden`), 그리기 유효성 검사가 참인지, 그린 대화가 지금 대화인지, 모은 id가 있는지, 그리고 좁은 화면에서 본문이 가려져 있지 않은지를 동기적으로 확인한다. 목록·초안이 본문을 가린 동안의 다시 그리기는 그 턴을 읽음으로 기록하지 않고, 본문으로 돌아온 그리기가 실제로 보인 턴만 보낸다. 숨긴 채 시작한 페이지의 첫 base 그리기와 숨기기 전에 시작한 상세 GET 응답 뒤의 그리기도 숨긴 상태에서 화면을 그리므로 이 확인이 없으면 보지 않은 대화가 읽음이 된다. 같은 id 묶음의 요청이 진행 중이면 다시 보내지 않고, 저장 커밋 알림으로 다시 그리면 미읽음 턴이 없어 요청이 이어지지 않는다. 실패해도 오류를 띄우지 않으며 남은 배지가 실패의 표시이고 다음 그리기에서 다시 보낸다. 열어 둔 대화에 새 답이 오면 변경 알림의 다시 그리기에서 같은 경로로 읽음이 되고, 탭이 다시 보이면 기존 visibilitychange 처리의 base 읽기가 대화를 다시 그려 그 그리기에서 읽음이 된다. 새 visibilitychange 처리기는 두지 않는다. 요청을 보낸 뒤 탭이 숨겨지는 경우는 막지 않는다. 보인 상태로 그린 턴이기 때문이다.

입력은 Enter 줄바꿈, Ctrl+Enter 전송이다. IME 조합 중에는 단축키·send를 무시하고 조합 종료 뒤 자동 전송을 예약하지 않는다. 입력부는 상태 줄·첨부 미리보기·입력 상자·설정 줄·모델 변경 안내·오류 순서다. 상태 줄에는 전달 안내와 수정 닫기, 단일 `중지` 버튼을 두며 안내가 없고 응답 중이면 `응답 중`을 보인다. 경과 시각은 진행 줄에만 두고 안내도 정지도 없으면 상태 줄을 숨긴다. 대화 화면의 빈 입력 상자는 한 줄에서 시작한다. 입력 상자는 첨부 `plus` 아이콘 버튼·내용에 따라 늘어나는 textarea·전송 순서이며 여러 줄에서는 양쪽 버튼을 아래에 붙인다. 전송은 글·첨부·재시도 확인 중일 때만 보이고 어떤 상태에서도 정지로 바뀌지 않는다. 설정 줄 왼쪽에는 응답 중에만 `끝나면 보내기`·`지금 끼어들기`를 두고 오른쪽에는 Fast·모델·추론 표시와 슬라이더·현재 값을 둔다. 좁은 화면에서는 설정 줄을 줄바꿈한다. 대기 입력에는 수정·취소·지금 보내기를 제공한다. 사용자 시각은 긴 말풍선에서도 접히지 않도록 말풍선 아래 상태 줄 맨 앞에 둔다. 결정 카드 답 턴은 별도의 사용자 영역·상태 줄을 그리지 않고, 질문 턴의 답한 카드 안에서 `✓` 답 줄들 뒤에 답 첨부와 보낸 시각·`결정 카드에 답함`·전달 상태 순서의 작은 줄을 오른쪽 아래에 둔다. 시각이 없으면 시각만 빼며 일반 턴의 상태 줄 위치와 대화 간격은 그대로 둔다. 답 영역 첫 줄에는 공유 프로필 이름·사진을 한 번 둔다. 답이 없는 대기·취소 턴에는 이 표시를 두지 않는다.

모델·추론 도구, 대화 누적 사용량, 턴별 모델·토큰 상세는 보조 블록이며 좁은 화면에서 각자의 펼침으로 접힌다. 접힌 동안에도 현재 모델 이름과 사용량 요약을 읽을 수 있고, 펼치면 원래의 컨트롤·수치가 그대로 나온다. 펼침은 페이지 메모리일 뿐 저장 선택이 아니며 펼치고 접는 것만으로 `/design/model`을 보내거나 textarea를 교체하지 않는다. 답 시각은 턴 상세와 같은 줄에 남아 접힌 뒤에도 읽히고, 넓은 화면은 이 줄을 예전처럼 한 줄로 쓴다. 펼침 상태는 DOM을 다시 만드는 모든 경로(설계 화면 갱신, 목록·초안 패널 그리기, 전송·대기열 변경의 재그리기)에서 다시 적용되며, 포커스는 교체되기 전 트리거에서 읽어 새 트리거로 옮긴다. 화면에서 사라진 턴의 펼침 기록은 지운다. 넓은 화면은 세 블록을 접지 않고 이전 배치 그대로 보이며 펼침 트리거도 두지 않는다. 원래 시각·응답 상태·오류·작업 기록·결정·승인 동작은 접는 블록에 넣지 않고 늘 보인다.

입력부의 높이는 작성·전송·중지가 화면 안에 남도록 나눈다. 입력부는 대화 영역 높이의 60%(최소 115px)까지만 차지하고, 그 안에서 상태 줄·입력 상자·전송·도구 줄·안내·오류는 줄지 않아 어떤 줄도 다른 줄 밑으로 겹치지 않는다. 첨부 미리보기는 최소 28px까지 줄어 자기 자리 안에서 스크롤하고, 펼친 모델 도구도 자기 상한(최대 16%) 안에서 스크롤하며, 모델 변경 안내·오류도 자기 상한(최대 8%) 안에서 스크롤한다(첨부 최대 18%). textarea는 기존 표준대로 대화 가용 높이의 40%까지만 늘어나고, 보조 영역이 0으로 축소되어 내용이 잘리는 경우는 없다. 그래도 모자라면 입력부 자체가 스크롤하므로 첨부가 많거나 키보드가 올라온 짧은 화면에서도 잘라내지 않고 안에서 끝까지 읽으면서 작성·전송·중지가 영역 안에 남는다. 모델 메뉴는 원래 입력부 DOM 안에서 native popover top layer로 열리므로 입력부의 스크롤 경계를 없애거나 메뉴를 다른 부모로 옮기지 않는다.

대화 화면은 진입과 새 대화 시작 때 `/api/settings`를 읽는다. 새 대화 시작은 이전 화면이 새 대화가 아닌 상태에서 새 대화를 그리는 경우(설계 화면 진입·기존 대화에서 이동)이며, 기존 대화 사이 이동·대화 갱신·새 대화에서 출처만 다른 새 대화로 옮기기에는 다시 읽지 않는다. 새 대화의 시작값은 서버 응답의 `design_model`(null이면 reviewer 첫 항목)이고, 시작된 새 대화의 선택은 화면이 소유하므로 다른 기기의 이후 고름이 작성 중 선택을 바꾸지 않는다. 첫 전송은 이 시작값을 명시 model로 보내 전송 시점 서버의 마지막 고름으로 바뀌지 않게 하며, 목록 밖 reviewer 대체 초기값도 §20.2의 입력 검증으로 수용한다. 모델 후보는 그 응답의 저장된 보일 모델뿐이며 역할 모델을 합치지 않는다. 현재 선택이 목록 밖이어도 그 값은 남겨 표시한다. 모델 칩은 모델 id만 보이고 전체 `provider / model`은 title과 목록에 남긴다. 모델 선택은 provider별 목록과 검색·추론 강도·Fast를 제공한다. 강도 단계는 저장 능력의 `none, low, medium, high, xhigh, max` 순서를 따른다. 미확인은 현재 값만 `지원 미확인`, 빈 목록은 현재 값만 `강도 미지원`으로 보이며 모델 선택으로 effort를 비우지 않는다. 목록 밖 저장 값도 `지원 목록에 없음`과 함께 보존하고 목록이 있으면 슬라이더로 목록 안 값으로 바꿀 수 있다. 전송 검증은 미확인이면 비어 있지 않은 effort를 허용하고 확인된 목록이면 목록 안 값 또는 같은 모델 역할의 저장 effort를 허용한다. 빈 effort는 항상 거부하며 빈 목록에서도 같은 모델 역할에 저장된 비어 있지 않은 effort는 허용한다. Fast는 effort와 독립된 service_tier 선택이며 저장 능력의 Fast tier가 있을 때만 버튼을 보이고 aria-pressed로 켜짐/꺼짐을 표시하며 실제 id를 쓴다. 추가 사용량 안내는 보이는 줄 없이 버튼 title과 접근 가능한 설명으로만 둔다. 숨김 자체로 저장 tier를 바꾸지 않으며 미지원 모델로 바뀌면 기본 tier로 돌리고 안내한다. `기본` 항목 없이 방 선택을 표시하고 모델·강도·Fast 변경은 즉시 `/design/model`로 직렬 저장하며, 새 대화에서도 `{chat:0, model}`을 현재 대화 출처로 보낸다. 저장 실패는 기존 오류 경로로 알리고 화면 선택은 남긴다. 상세 조회는 방 모델(없으면 §20.2의 초기값)을 주며 새로고침·다른 기기에도 적용된다. 선택 변경은 이미 수용된 턴을 바꾸지 않는다.

이 화면의 고름 저장과 시작값 읽기는 다음 순서를 따른다. 컨트롤러는 마지막으로 안 시작값 `knownStart`, 고름 세대 `pickChange`, 가장 최근 고름의 저장 실패 여부 `pickUnsaved`를 가진다. `knownStart`는 이 화면의 고름과 실제로 적용한 설정 응답 중 나중 값이다. `saveModel`은 부를 때마다 `pickChange`를 올리고 `knownStart`를 고른 값으로, `pickUnsaved`를 false로 한다. 그 저장이 실패했고 현재 세대가 그 저장의 세대와 같으면 `pickUnsaved`를 true로 한다. 방 모델 적용(`setRoomModel`)은 이 세 값을 바꾸지 않는다.

1. 설정을 읽는 그리기는 시작 때 `pickChange`와 그 순간의 `modelWrites`를 기억한다. 대화 목록·상세는 기다리지 않고 요청하되, `/api/settings`만 기억한 저장 큐가 끝난 뒤 요청한다. 큐는 실패도 잡아 끝내며 저장 실패를 자동 재전송하거나 이 대기에 새 시간 제한을 두지 않는다. 다른 탭·기기의 진행 중 저장은 기다리지 않는다.
2. 지난 그리기 순번의 응답은 버린다. 최신 응답은 `settings`에 반영하되, 기다리거나 읽는 사이 `pickChange`가 바뀌었으면 `knownStart`를 시작값으로 쓴다. 읽기보다 나중의 고름은 그 응답에 없을 수 있기 때문이다.
3. 세대가 같고 `pickUnsaved`가 true여도 `knownStart`를 쓴다. 새 대화 시작에 이 값을 쓰면 `pickUnsaved`를 false로 하므로 실패한 고름은 바로 다음 새 대화 하나에만 반영한다. 서버에 남지 않은 마지막 고름을 지키되 이후 서버의 마지막 고름을 계속 가리지 않기 위한 경계다.
4. 그 밖에는 응답의 `design_model`(null이면 reviewer 첫 항목)을 쓰고 `knownStart`도 그 값으로 바꾼다. 앞선 저장이 성공한 뒤 다른 기기가 고른 값이 있으면 이 응답의 값이 마지막 고름이다.

새 대화는 이렇게 정한 모델·추론·Fast로 시작한다. 진입 대상이 기존 대화이면 방 모델을 표시하고 정한 시작값은 `knownStart`에만 남긴다. 진입 때 설정 조회가 실패하면 화면 오류로 처리한다. 기존 대화에서 새 대화로 옮길 때 설정 조회가 실패하면 이전 `settings`를 유지하고 `knownStart`(없으면 reviewer 첫 항목)로 새 대화를 그려 계속 입력할 수 있게 하며, `pickUnsaved`를 false로 한다. 오류는 기존 `fail` 경로로 알린다. 읽기보다 나중의 고름과 다음 새 대화 한 번에 쓰는 실패한 고름 외에는 로컬 값이 서버의 시작값을 덮지 않는다.

대화 메뉴와 모델 선택의 위치·최대 크기는 셸이 제공하는 가시 영역과 안전 영역을 사용하며, 트리거 위·아래 중 가능한 쪽에서 열린다. 셸은 viewport 변경 때 열린 표면의 위치만 다시 맞추고 검색어·활성 옵션·포커스·작성값·대화 대상은 건드리지 않는다. 모델 선택은 원래 DOM 안의 검색·키보드 선택과 목록 이벤트 위임을 그대로 사용한다. 첫 열림과 재열림은 검색 초기화·옵션 렌더 뒤의 내용으로 위치를 정한다. 열린 목록의 검색 결과나 모델 후보가 바뀌어도 같은 렌더 경계에서 최종 내용으로 다시 배치한 뒤 활성 옵션을 드러내므로, 이전의 짧거나 빈 목록 높이로 위쪽 위치를 고정하지 않는다. 이 재배치는 검색 입력·선택 범위와 활성 옵션을 초기화하지 않는다. 닫힌 메뉴는 선택 요청을 받지 않으며, 안쪽 메뉴가 Esc를 먼저 소비하고 선택·Esc·바깥 누름 뒤 보이는 현재 트리거로 포커스를 돌린다. native popover의 비동기 toggle 알림은 실제 열림 상태를 읽어 빠른 닫힘·재열림의 검색을 지우지 않는다. 대화 설정 dialog는 공용 dialogShell의 제목·본문·확정 쌍을 사용하고 본문만 스크롤한다. viewport 변경과 저장 실패는 폼·오류·캡처한 chat 대상을 유지하며 재확정도 같은 chat을 보낸다. 닫힐 때 원래 트리거가 교체되었으면 현재 대화 머리의 대응 버튼, 본문이 가려졌으면 목록의 보이는 복귀 버튼으로 포커스를 돌린다.

모든 대화는 저장된 공유 프로필 이름(빈칸이면 `비서`)과 사진을 대화 머리·답 머리에 쓴다. 대화 머리에는 저장 제목·누적 사용량·최신 컨텍스트와 등록 초안의 Goal 링크가 있고 메뉴는 설정(모드·폴더)·압축·초기화·삭제를 제공한다. 삭제는 dialog에서 한 번 확인한다. 사진은 둥글게 보이며 없으면 채팅 아이콘, alt는 이름이다. 설정에서 이름·사진을 바꾼 뒤 같은 문서로 대화 화면에 들어가도 새 프로필을 쓴다. Telegram 이름·사진과 승인 머리 문구는 콘솔 프로필과 별개로 유지한다.

작성 text와 파일 Blob은 chat별 IndexedDB에 보존한다. 비동기 복원·파일 처리·전송 응답은 현재 editor와 변경 세대를 확인하여 새 작성값을 덮지 않는다. 수용 200 전까지는 입력을 지우지 않고, 응답 뒤에는 그 요청에 포함된 text·파일만 제거한다. 첫 전송이 새 chat을 만들면 id를 채택하므로 뒤의 GET 실패를 새 chat 재전송으로 처리하지 않는다. 전송 의도는 출처와 payload를 함께 비교한다. 4xx처럼 수용하지 않았음이 확정된 뒤 출처를 바꾸면 작성값은 그대로 두되 새 request_id로 선택한 출처에 보낸다. 5xx·연결 오류로 전송 결과가 불확실하면 출처를 바꿔도 원래 출처의 같은 request_id·payload로 결과를 확인한다. 서버가 수용한 입력과 브라우저의 작성값을 분리하는 이유다. 저장소 실패가 현재 composer를 지우지 않는다.

첨부는 파일 선택·붙여넣기로 더하고 클라이언트도 개수·합계·형식을 선검사한다. 긴 변이 2,000px를 넘는 이미지는 비율을 유지해 canvas로 줄이고 원 MIME으로 재인코딩한다(JPEG 품질 0.9). 전송할 최종 bytes에서 canvas 미리보기를 만들며 data/object URL은 쓰지 않는다. 사용한 bitmap은 닫고 파일 처리 실패는 그 파일만 제외한다. 서버의 원본 검사는 생략하지 않는다. 저장 첨부는 이미지 미리보기·이름·크기와 새 탭 링크로 보인다.

같은 대화 갱신은 연결된 입력 DOM과 progress node를 보존한다. 읽기 위치는 하단 40px 이내이면 하단 추적, 아니면 메시지 anchor 키와 상단 offset을 보존한다. reply·이미지 로딩·초안 열기·입력 높이 변화에도 이 기준을 적용한다. 전송 뒤에 과거를 읽던 사람을 강제로 아래로 보내지 않고 스트림에 `새 응답으로 이동`을 제공한다. 시각은 로컬 HH:MM, 날짜가 바뀌면 구분선을 보인다.

사용량은 턴과 대화 누적 입력(캐시 포함)·캐시·출력을 구분한다. 컨텍스트 점유율은 최신 본 요청 완료 하나의 input/창이다. compaction delta나 누적 사용량을 합하지 않는다. 실제 응답 target이 선택 target과 같으면 spec 창, 다르면 그 응답 모델의 저장 능력 창이나 내장 표이고 모르면 0으로 남긴다. 대화의 최신 측정은 입력 id가 아니라 실제 run 순서로 고른다. 선택만 바뀌었으면 `다음 요청에서 확인`, 응답 측정 없으면 `측정값 없음`, 측정은 있으나 창을 모르면 `창 크기 미확인`으로 구분한다.

답과 초안의 Markdown은 전체를 먼저 escape하고 제목·목록·표·링크·코드 등을 그린다. 정확한 svg/html fenced 블록은 200,000자 이하일 때만 `sandbox="allow-scripts"` iframe의 `/visual#<encoded content>`로 그린다. 같은 origin 권한은 주지 않고 부모의 현재 색 변수만 전달한다. iframe은 Markdown 그림 틀로 감싸 본문과 경계를 나누고, 틀과 그림 뒤에는 콘솔 배경을 칠하지 않는다. 틀의 테두리·모서리·안쪽 여백은 UI 디자인 표준 §5.17을 따른다. 그림 문서 body는 margin 0·배경 투명이며, 설계자에게도 콘솔이 틀을 그리므로 그림의 가장 바깥 요소에 배경을 칠하지 않도록 지시한다. 콘솔은 그림의 색과 의도를 바꾸지 않도록 모델이 작성한 배경을 지우거나 덮어쓰지 않는다. 그림의 height 메시지도 해당 iframe에서 온 것인지 확인한다. 큰 블록은 틀 없이 코드로 남긴다. 일반 raw HTML은 실행하지 않고 text로 보인다. 생성 그림이 콘솔 DOM이나 제어 권한을 얻지 않게 하는 경계다.

### 20.10 HTTP 경로

읽기·쓰기의 공통 same-origin·Sec-Fetch-Site·요청 검증은 §18을 따른다. 대화 상세·첨부·stream 읽기와 설계 쓰기는 `project=<id>` query를 한 번 받으며 생략하면 시작 프로젝트다. 등록되지 않은 출처·중복 project·미지 query는 400이다(stream은 turn·run·after도 받는다). 상세의 chat에도 project·project_name을 붙인다. 대상 DB 읽기는 모델 표시용 설정을 바꾸지 않고 콘솔의 공유 설정을 사용한다. 아래 경로의 본문은 모르는 필드를 거부한다. `/design/send`·`/design/queue/edit`·`/design/choice/answer`는 첨부의 base64를 감당하도록 16 MiB, 나머지 설계 쓰기는 64 KiB 제한이다. 본문 한도 초과는 질문 소비 전에 400으로 거부한다.

| 경로 | 계약 |
| --- | --- |
| `GET /api/design` | 모든 출처의 대화 목록과 projects·partial·registry_error. 읽지 못한 출처는 오류로 남기고 나머지를 반환한다. 각 행에 project·project_name을 붙인다. query는 받지 않는다. id·제목·kind·mode·folders·checkpoint 유무·model·pending·running·pending_choice·error·unread_answers·unread_errors·시각·상태. `running`은 §20.1의 작업 중 판정 bool이며 pending과 구별한다. 읽지 않은 답·오류 수는 그 대화의 미읽음 턴을 오류 유무로 나눈 수이며 Telegram 대화는 0이다. |
| `GET /api/design/<chat>` | chat·turns·drafts. drafts는 id·title·revision·goal_id·body·ready(bool) 목록이다. ready는 `DesignReady`의 등록 준비 판정이다. chat에는 kind·mode·folders·checkpoint 유무·model·running·queue_paused·last_design_turn_id·current_run·stopping·누적 usage·최신 context 측정. `running`은 목록과 같은 §20.1 판정이며 stream terminal의 chat에도 싣는다. 턴의 `answer`는 답·빈 줄·안내 순서의 표시용 결합값이며 둘 중 하나가 비면 다른 하나만 쓴다. 별도 notice 필드는 노출하지 않는다. 턴은 text·kind·답·오류·시각·run·usage·model·answered_model·context_*·첨부 메타(data 제외)·decision·draft_action·accepts_choices·delivery·edit_version·request_id·previous/source_turn_id·unread와 승인 asks·blocked·undo. 두 GET은 읽음 상태를 바꾸지 않는다. |
| `GET /api/design/attachment/<id>` | 원 bytes, 원 MIME(text는 UTF-8 charset)·inline·nosniff. 없으면 404. |
| `GET /api/design/stream/<chat>` | turn·run·cursor를 검증한 표시용 SSE. 잘못된 주소·cursor는 400, 없음 404, 소유권 불일치 409. |
| `GET /api/settings` | `design_model`에 요청 시점 §20.2의 초기 모델(창 포함)을 준다. 초기값을 해석할 수 없으면 null이다. provider에 묻거나 마지막 선택을 쓰지 않는다. |
| `POST /design/model` | `{chat, model}`. chat 0은 대화를 만들거나 바꾸지 않고 검증한 선택만 기록한다. 양수 chat은 존재하는 쓰기 가능한 방에 먼저 선택을 저장한 뒤 같은 값을 시작 프로젝트 설정 디렉터리의 `design-model.json`에 기록한다. 두 경우 모두 §20.2의 보일 모델 고름 검증·64 KiB·same-origin 경계이며 음수 chat·잘못된 모델은 400이고 파일을 바꾸지 않는다. 파일 쓰기가 끝난 뒤 200 `{chat, model}`(창 포함)을 반환한다. 방 저장 뒤 파일 쓰기가 실패하면 500이고 방 선택은 남는다. 입력을 만들거나 엔진을 깨우지 않는다. |
| `POST /design/send` | `{chat, text, attachments?, model?, mode?, request_id?, accepts_choices?}`. chat 0은 새 대화. text 32 KiB 이하, 공백만이면 첨부 필요. model 해석 뒤 원자 수용하고 깨운다. Goal 등록 여부로 입력을 막지 않는다. |
| `POST /design/queue/edit` | chat·turn·edit_version와 새 입력 snapshot. 미실행 queued만 CAS 수정. |
| `POST /design/queue/cancel`, `/design/queue/now` | `{chat, turn, edit_version}`. 미실행 queued 취소 또는 승격. 같은 직전 version으로 같은 cancel/promote를 재요청하면 현재 결과를 반환한다. |
| `POST /design/choice/answer` | chat·source_turn_id·request_id, questions와 같은 길이의 answers(각각 option_id?, text?, attachments?:[{name,mime,data}]), 선택 model·accepts_choices. 답마다 선택지·글·첨부 중 하나 이상이며 text 합 32 KiB, 첨부는 턴 전체에 §20.2를 적용한다. 최상위 text·attachments와 queue/steer는 400이다. 질문 소비·answer 입력·첨부를 원자 수용한다. |
| `POST /design/delete` | `{chat}`. §20.1의 작업 중이면 409 `작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.`, 없는 대화는 404다. 정지 의도만 저장된 상태나 답 저장 뒤 열린 run도 삭제를 거부한다. 대기 중이면 아직 실행하지 않은 입력을 포함해 지우고 200이다. |
| `POST /design/stop` | `{chat, turn}` 양수. 없음 404, 다른 대화·이미 처리됨 409. 저장된 정지 의도와 wake를 반환한다. |
| `POST /design/read` | `{chat, turns}`. 그 대화의 지정한 미읽음 턴만 한 transaction에서 읽음으로 바꾸고 실제로 바뀐 수를 `{chat, read}`로 반환한다. 다른 대화의 턴 id는 바꾸지 않으며 대화의 `updated_at`도 바꾸지 않아 목록 순서가 읽음으로 바뀌지 않는다. chat이 양수가 아니거나 turns가 비었거나 양수가 아닌 id가 있으면 400, 없는 대화는 404다. 엔진을 깨우지 않고 store 커밋 알림이 목록을 갱신한다. |
| `POST /design/register` | `{chat, goal, revision}`. chat·revision 양수와 Goal id 형식을 검증하고 등록 준비 판본을 모델 없이 등록한다. 성공은 200 `{goal, warning}`이며 issue 실패도 warning으로 남긴다. `ErrDesignNotReady`·`ErrDesignDraftChanged`·`ErrDesignAlreadyRegistered`는 409 `등록 준비가 된 판본이 아닙니다. 대화를 다시 확인하세요.`, 없는 대화는 404, 잘못된 입력은 400이다. |

마지막 선택 파일은 `/design/model`만 쓴다. 전송·질문 답·대기 수정·상세 읽기는 파일을 쓰지 않는다. 사용한 모델이 아니라 사람이 고른 모델을 다음 새 대화의 시작값으로 삼기 위해서다.

일반 입력 수용·큐·질문 답 성공은 `{chat, turn, input}`을 반환한다. 큐 version 변경·다른 최초 의도·미답 질문 등의 상태 충돌은 409이며 실패 시 최신 상태를 다시 읽어야 한다. 첨부·입력 검증은 400, 읽기/저장 자체의 실패는 500이다. 경로·결과를 받은 사실과 실제 모델 실행·Goal 등록 완료를 구분한다.

### 20.11 대화 checkpoint와 초기화

일반 턴 시작 때 Conversation 본문이 39,900 rune을 넘으면 압축되지 않은 완료 턴을 오래된 쪽부터 골라 남는 본문이 절반 이하가 될 때까지 접는다. 최신 완료 턴 하나는 남긴다. ready·queued·steer·running의 미완료 입력은 대상이 아니며, id가 오래됐더라도 나중에 완료되면 문맥에 들어온다. 화면의 턴·첨부·초안은 지우지 않는다.

`RequestDesignCompact`는 방 모델을 snapshot한 kind `compact` 입력을 수용하고 대기열을 연다. 이 턴은 대화 job 자리에서 stage `design`으로 실행하며 압축되지 않은 완료 턴 전부를 접는다. 도구를 실행하지 않고 `압축했습니다 (<n>턴)`으로 답한다. 대상이 없으면 0턴이다. 재시작으로 끊긴 compact는 다시 실행할 수 있다.

요약 요청은 §7.5의 `ChatCheckpointRequest`로 이전 checkpoint의 다섯 필드와 대상 턴 블록만 보낸다. 응답은 `MergeChatCheckpoint`로 병합한다. decisions·notes는 합집합, 나머지는 활성 전체 목록으로 교체하며 null은 이전 값을 유지한다. 저장은 checkpoint와 대상 id 각각의 `compacted_at`을 한 writer transaction에서 함께 바꾼다. 대상 run의 `AssistantTaintedRuns`가 하나라도 참이면 `checkpoint_tainted=1`이며 이후 깨끗한 압축도 이를 지우지 않는다. 요약 전송·응답·사용량은 해당 run의 events·usage에 남기고 성공 응답의 출력·요약 경과 시간은 같은 턴의 잔여 한도에서 뺀다. 전환 전 실패한 Tried 사용량은 §7.6대로 사용량에만 합치고 실행 토큰 예산에서는 빼지 않는다.

성공은 `compaction` note에 `{chat, removed_turns, chars_before, chars_after, tainted}`를 남긴다. 문자 수는 checkpoint와 남은 본문의 rune 수다. provider 오류·JSON 불일치·입력 감소 실패는 `compaction_failed` note를 남기고 원 checkpoint·표식을 유지한다. 자동 압축은 턴마다 한 번만 시도하고 일반 답은 전체 문맥으로 진행한다. 수동 실패의 답은 `압축하지 못했습니다.`다. 취소나 턴 한도 소진은 계속 실행할 권한이 아니므로 정상 수명·예산 실패 처리를 따른다.

`ResetDesignChat`은 압축되지 않은 완료 턴 전부에 `compacted_at`을 찍고 `checkpoint=''`, `checkpoint_tainted=0`으로 만든다. 미완료 입력·기존 턴의 내용·첨부·초안은 그대로다. 이미 표식이 찍힌 대상은 압축 저장 transaction이 거부하므로 초기화 전에 시작한 늦은 요약이 checkpoint를 되살리지 못한다.
