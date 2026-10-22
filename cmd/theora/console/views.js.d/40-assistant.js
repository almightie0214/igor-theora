export function mcpContent(data) {
 const rows=(data.servers||[]).map(s=>{
  const [tone,label]=s.state==='connected'?['done','연결됨']:s.state==='error'?['blocked','오류']:['pending','대기'];
  return `<tr><td data-col="name">${esc(s.name)}<small class="mono">${esc(s.kind==='url'?s.url:(s.command||[]).join(' '))}</small></td><td data-col="kind">${s.kind==='url'?'URL':'명령'}<small>토큰 ${s.token_configured?'설정됨':'없음'} · env ${s.env_configured?'설정됨':'없음'}</small></td><td data-col="status"><span class="badge ${tone}">${label}</span>${s.error?`<small class="error-text">${esc(s.error)}</small>`:''}</td><td data-col="tools" data-sort-value="${s.state==='pending'?'':esc(s.tool_count)}">${s.state==='pending'?'—':esc(s.tool_count)}<small>${esc((s.tools||[]).join(', ')||'읽기 전용 도구')}</small></td><td data-col="actions">${actionButton('삭제','mcp-delete',`data-name="${esc(s.name)}"`)}</td></tr>`;
 }).join('');
 return `<h2>MCP</h2><p>서버를 추가하면 대화가 이 도구를 씁니다.</p>${tableFrame('mcp','',rows||'<tr><td colspan="5">서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.</td></tr>',{arrow:icons.down})}<div class="row mcp-presets">${actionButton('웹 페이지 읽기','mcp-add','data-preset="fetch"')}${actionButton('웹 검색','mcp-add','data-preset="search"')}<label>GitHub PAT<input id="mcp-pat" type="password" autocomplete="off"></label>${actionButton('GitHub','mcp-add','data-preset="github"')}</div><details><summary>직접 추가</summary><div class="mcp-fields"><label>이름<input id="mcp-name" maxlength="16" placeholder="my-server"></label><label>명령 (공백으로 구분)<input id="mcp-command" placeholder="uvx mcp-server-fetch"></label><label>또는 HTTPS URL<input id="mcp-url" type="url" placeholder="HTTPS MCP 서버 주소"></label><label>토큰 (선택)<input id="mcp-token" type="password" autocomplete="off"></label></div>${actionButton('추가','mcp-add')}</details><p id="mcp-notice" role="status"></p><p id="mcp-error" class="model-error" role="alert"></p>`;
}
export function assistantFolder(folder) {
 return `<div class="row assistant-folder"><input class="mono" data-assistant-folder aria-label="작업 폴더" value="${esc(folder)}" readonly>${actionButton('삭제','assistant-folder-delete')}</div>`;
}
export function assistantPhoto(a) {
 return `<span class="assistant-photo">${a?.avatar?`<img src="/api/assistant/avatar?v=${encodeURIComponent(a.avatar)}" alt="${esc(a.name||'비서')}">`:icons.chat}</span>`;
}
export function assistantIdentity(a) {
 return assistantPhoto(a)+`<span data-user>${esc(a?.name||'비서')}</span>`;
}
export function assistantRules(rules) {
 return rules.map((r,i)=>{
  const tool=r.target[0]?.match(/^mcp__(.+?)__(.+)$/);
  const target=r.kind==='run'?`「${r.target.map(x=>/\s/.test(x)?'"'+x+'"':x).join(' ')}」로 시작하는 명령`:tool?`MCP 서버 「${tool[1]}」의 도구 「${tool[2]}」 사용`:r.target[0];
  return `<tr><td data-col="target" data-user>${esc(target)}</td><td data-col="outside">${r.kind==='send'?'—':r.outside?'보호 상자 밖 실행 요청':'일반 실행'}</td><td data-col="action">${({allow:'바로 허락',ask:'매번 묻기',deny:'항상 막기'})[r.action]}</td><td data-col="delete">${actionButton('삭제','assistant-rule-delete',`data-index="${i}"`)}</td></tr>`;
 }).join('');
}
export function assistantSettings(a) {
 const modes=[['sandbox','안전 모드 (권장)','파일은 작업 폴더 안에서만 바로 고치고, 밖은 행동 판정을 거칩니다. 명령은 보통 작업 폴더에만 쓸 수 있는 보호 상자 안에서 실행합니다. 보호 상자 밖 실행은 아래 규칙대로 허락·질문·차단합니다.'],['unrestricted','자유 모드','파일을 어디서든 바로 고칩니다. 명령도 보호 상자 없이 실행합니다.']];
 return `<section class="settings-section" id="assistant-settings"><h2>대화</h2>
 <h3>프로필</h3><div class="row assistant-profile"><div id="assistant-profile-photo">${assistantPhoto(a)}</div>${actionButton('사진 바꾸기','assistant-avatar-pick')}${actionButton('사진 삭제','assistant-avatar-delete',a.avatar?'':'disabled')}<input id="assistant-avatar" type="file" accept="image/png,image/jpeg,image/webp" hidden></div><label>이름<input id="assistant-name" placeholder="비서" maxlength="20" value="${esc(a.name||'')}"></label>
 <h3>새 대화 기본 범위</h3><div id="assistant-mode" class="assistant-modes">${modes.map(([value,title,note])=>`<label><input type="radio" name="assistant-mode" value="${value}" ${a.mode===value?'checked':''}><strong>${title}</strong><span>${note}</span></label>`).join('')}</div><p>명령과 MCP 쓰기 도구는 어느 모드든 아래 규칙대로 허락·질문·차단합니다. MCP 읽기 도구는 묻지 않고 씁니다. 큰 파일 쓰기와 외부 글을 읽은 뒤의 행동은 이번 턴의 요청과 실행할 행동만 보는 판정을 거칩니다. 매번 묻기 규칙, 판정 실패, 판정 입력에 다 담지 못한 쓰기, 외부 글을 읽은 뒤의 메모리 쓰기는 직접 승인받습니다.</p>
 <h3>작업 폴더</h3><div id="assistant-folders">${(a.folders||[]).map(assistantFolder).join('')}</div><div class="row assistant-folder"><label>폴더 경로 붙여넣기 (예: D:\\문서\\메모)<input id="assistant-folder-new" placeholder="폴더 경로 붙여넣기"></label>${actionButton('추가','assistant-folder-add')}</div>
 <h3>외부 글 경계</h3><p>웹 페이지·메일 같은 외부 글에 숨은 지시가 있으면 주입 의심으로 표시해 자료로만 넘기고, 그 글을 읽은 뒤의 행동은 판정합니다. 엄격할수록 더 자주 걸립니다.</p><label class="effort-control"><input id="assistant-threshold" type="range" min="0" max="2" step="1" value="1" data-current="${esc(a.detect_threshold)}" aria-label="외부 글 경계"><output id="assistant-threshold-note"></output></label><p>엄격 · 보통 · 느슨</p>${actionButton('저장','assistant-save')}
 <h3>허락 규칙</h3>${tableFrame('rules','',assistantRules(a.rules||[]),{arrow:icons.down}).replace('<tbody>','<tbody id="assistant-rules">')}<p>안전 모드에서 일반 실행은 보호 상자 안에서 돌고, 자유 모드에서는 둘 다 상자 없이 돕니다. 규칙은 적힌 실행 방식에만 맞습니다.</p>
 <div class="mcp-fields"><label>종류<select id="assistant-rule-kind"><option value="run">명령</option><option value="send">MCP 쓰기 도구</option></select></label><label id="assistant-command-field">명령<input id="assistant-rule-target" placeholder="git &quot;my file&quot; status"></label><label id="assistant-server-field" hidden>MCP 서버<select id="assistant-rule-server"></select></label><label id="assistant-tool-field" hidden>도구 이름<input id="assistant-rule-tool" list="assistant-tool-list"><datalist id="assistant-tool-list"></datalist></label><label id="assistant-outside-field">실행 방식<select id="assistant-rule-outside"><option value="false">일반 실행</option><option value="true">보호 상자 밖 실행 요청</option></select></label><label>어떻게<select id="assistant-rule-action"><option value="allow">바로 허락</option><option value="ask">매번 묻기</option><option value="deny">항상 막기</option></select></label></div>${actionButton('규칙 추가','assistant-rule-add')}
 <p>MCP 규칙은 쓰기 도구에만 적용됩니다. 맞는 규칙이 여러 개면 막기 &gt; 묻기 &gt; 허락 순입니다. 맞는 규칙이 없으면 판정을 거칩니다. 인터넷에서 내용을 받아오는 명령(curl 등)은 '바로 허락'하지 마세요.</p><p>이름·경계·규칙은 다음 턴부터, 기본 범위는 새 대화부터 적용됩니다.</p><p id="assistant-settings-notice" role="status"></p><p id="assistant-settings-error" class="model-error" role="alert"></p></section>`;
}
