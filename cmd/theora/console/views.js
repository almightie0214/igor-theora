import {card,graphLayout,graphRoutes} from './graph.js';
import {tableFrame,tableDef,columnCount} from './table.js';
export {columnCount,tableFrame};

export const themes=[
 {id:'light',name:'기본 라이트',scheme:'light'},
 {id:'dark',name:'기본 다크',scheme:'dark'},
 {id:'paper-clay',name:'점토',scheme:'light'},
 {id:'parchment',name:'양피지',scheme:'light'},
 {id:'newsprint',name:'신문',scheme:'light'},
 {id:'mint',name:'민트',scheme:'light'},
 {id:'apricot',name:'살구',scheme:'light'},
 {id:'plum-ink',name:'자주',scheme:'light'},
 {id:'raspberry',name:'산딸기',scheme:'light'},
 {id:'grass',name:'잔디',scheme:'light'},
 {id:'lavender',name:'라벤더',scheme:'light'},
 {id:'peach',name:'복숭아',scheme:'light'},
 {id:'moss',name:'이끼',scheme:'light'},
 {id:'lime-void',name:'라임',scheme:'dark'},
 {id:'emerald',name:'에메랄드',scheme:'dark'},
 {id:'coral-void',name:'산호',scheme:'dark'},
 {id:'plum',name:'자두',scheme:'dark'},
 {id:'walnut',name:'호두',scheme:'dark'},
 {id:'deep-sea',name:'심해',scheme:'dark'},
 {id:'night-sky',name:'밤하늘',scheme:'dark'},
 {id:'deep-green',name:'심록',scheme:'dark'},
 {id:'stage',name:'무대',scheme:'dark'},
 {id:'graphite',name:'흑연',scheme:'dark'},
 {id:'paper-plane',name:'종이비행기',scheme:'dark'},
 {id:'rust',name:'녹',scheme:'dark'},
 {id:'wine',name:'포도주',scheme:'dark'},
 {id:'teal-deep',name:'청록',scheme:'dark'},
 {id:'indigo-star',name:'노랑별',scheme:'dark'},
];

export const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
export function themeCards(themes, customs, current) {
 return [...themes,...customs].map(({id,name,scheme,base})=>`<button type="button" class="theme-card" data-theme="${esc(base||id)}" data-scheme="${esc(scheme)}" ${base?`data-custom="${esc(id)}"`:""} aria-pressed="${id===current}">
  <span class="theme-mock" aria-hidden="true">
   <span class="theme-run">구현자 <span>run 12</span></span>
   <span class="theme-log"><span class="theme-read">읽기</span> console.js</span>
   <span class="theme-log theme-note">변경 사항을 확인합니다</span>
   <span class="theme-actions"><span class="theme-primary">시작</span><span class="theme-link">상세 보기</span></span>
  </span><span>${esc(name)}</span></button>`).join('')+`<button type="button" class="theme-card" data-maker>${icons.plus}<span>직접 만들기</span></button>`;
}
// Escape the complete input before any Markdown conversion; raw HTML stays text.
export function md(text) {
 const escaped = esc(text);
 return mdBlocks(escaped.replace(/\r\n?/g,'\n').split('\n'));
}
function mdInline(text) {
 return text.replace(/`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)]+)\)/g, (match,code,bold,label,url)=>{
  if(code!==undefined)return `<code>${code}</code>`;
  if(bold!==undefined)return `<strong>${mdInline(bold)}</strong>`;
  const safe=/^https?:\/\//i.test(url) || !/^(?:[a-z][a-z\d+.-]*:|\/\/|\\)/i.test(url);
  // Browsers strip leading C0 controls when parsing URLs; never emit them.
  return safe && !/[\x00-\x1f\x7f\s\\]/.test(url)?`<a href="${url}" rel="noopener noreferrer">${mdInline(label)}</a>`:mdInline(label);
 });
}
const mdItem = line => /^( {0,4})(-|\d+\.) +(.*)$/.exec(line);
function mdList(lines, start, depth=0) {
 const first=mdItem(lines[start]), indent=first[1].length, tag=first[2]==='-'?'ul':'ol';
 let html=`<${tag}>`, i=start;
 while(i<lines.length) {
  const item=mdItem(lines[i]);
  if(!item || item[1].length!==indent || (item[2]==='-'?'ul':'ol')!==tag)break;
  const check=/^\[([ xX])\] +(.*)$/.exec(item[3]);
  html+='<li>'+(check?`<input type="checkbox" disabled${check[1]!==' '?' checked':''}> ${mdInline(check[2])}`:mdInline(item[3]));i++;
  if(depth===0 && mdItem(lines[i]||'')?.[1].length>indent) {
   const nested=mdList(lines,i,1);html+=nested.html;i=nested.end;
  }
  html+='</li>';
 }
 return {html:html+`</${tag}>`,end:i};
}
function mdVisual(code) {
 const raw=code.replace(/&(?:amp|lt|gt|quot|#39);/g, entity=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[entity]));
 if(raw.length>200000)return `<pre><code>${code}</code></pre>`;
 const colors=typeof document==='undefined'?'':(()=>{
  const style=getComputedStyle(document.documentElement);
  return `color-scheme:${style.colorScheme};`+['--text','--text-sub','--bg-sub','--line','--accent','--done','--warn','--blocked'].map(name=>`${name}:${style.getPropertyValue(name)};`).join('');
 })();
 const head=`<style>:root{${colors}}body{margin:0;background:transparent;color:var(--text);font:400 14px/23px Pretendard,system-ui,"Malgun Gothic",sans-serif}</style><script>(()=>{const height=()=>parent.postMessage({mdVisualHeight:document.documentElement.scrollHeight},'*');addEventListener('load',height);new ResizeObserver(height).observe(document.documentElement);})();</script>`;
 return `<iframe class="md-visual" sandbox="allow-scripts" src="/visual#${encodeURIComponent(head+raw)}" title="그림"></iframe>`;
}
const mdCells = line => line.trim().replace(/^\||(?<!\\)\|$/g,'').split(/(?<!\\)\|/).map(cell=>cell.trim().replace(/\\\|/g,'|'));
// A Markdown table owns no fixed columns, so each ordinal is a column of this text's own
// configuration. The escaped cell text keys the column and names it for assistive tech, while
// the existing inline conversion supplies what the head shows.
function mdTable(head,rows) {
 const cols=head.map((_,n)=>String(n));
 const columns=Object.fromEntries(head.map((cell,n)=>[String(n),{label:cell,head:mdInline(cell),min:64,width:64}]));
 const def={name:'markdown',label:'Markdown',class:'markdown-table',dom:true,memory:'page',cols,room:cols.at(-1),saved:cols.slice(0,-1),columns,sorts:Object.fromEntries(cols.map(key=>[key,'asc']))};
 return tableFrame(def,'',rows,{arrow:icons.down});
}
function mdBlocks(lines) {
 let html='', i=0;
 while(i<lines.length) {
  const line=lines[i];
  if(!line.trim()){i++;continue;}
  if(/^```/.test(line)) {
   const code=[];i++;
   while(i<lines.length && !/^```\s*$/.test(lines[i]))code.push(lines[i++]);
   const body=code.join('\n');
   html+=/^```(?:svg|html)$/.test(line)?mdVisual(body):`<pre><code>${body}</code></pre>`;if(i<lines.length)i++;continue;
  }
  const heading=/^(#{1,4}) +(.*)$/.exec(line);
  if(heading){html+=`<h${heading[1].length}>${mdInline(heading[2])}</h${heading[1].length}>`;i++;continue;}
  if(/^&gt; ?/.test(line)) {
   const quote=[];while(i<lines.length && /^&gt; ?/.test(lines[i]))quote.push(lines[i++].replace(/^&gt; ?/,''));
   html+=`<blockquote>${mdBlocks(quote)}</blockquote>`;continue;
  }
  if(line.includes('|') && i+1<lines.length && mdCells(lines[i+1]).every(cell=>/^:?-{3,}:?$/.test(cell))) {
   const head=mdCells(line),rows=[];i+=2;
   while(i<lines.length && lines[i].includes('|'))rows.push('<tr>'+mdCells(lines[i++]).map((cell,n)=>`<td data-col="${n}">${mdInline(cell)}</td>`).join('')+'</tr>');
   html+=mdTable(head,rows.join(''));continue;
  }
  if(mdItem(line)){const list=mdList(lines,i);html+=list.html;i=list.end;continue;}
  const paragraph=[line];i++;
  while(i<lines.length && lines[i].trim() && !/^(?:#{1,4} |```|&gt;)/.test(lines[i]) && !mdItem(lines[i])) {
   if(lines[i].includes('|') && lines[i+1] && mdCells(lines[i+1]).every(cell=>/^:?-{3,}:?$/.test(cell)))break;
   paragraph.push(lines[i++]);
  }
  html+=`<p>${mdInline(paragraph.join('\n'))}</p>`;
 }
 return html;
}
const icon = (name,body) => `<svg data-icon="${name}" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.25" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
export const icons = {
 play: icon('play','<path d="M6 3l14 9-14 9z"/>'),
 square: icon('square','<rect x="4" y="4" width="16" height="16" rx="2"/>'),
 pause: icon('pause','<rect x="14" y="4" width="4" height="16" rx="1"/><rect x="6" y="4" width="4" height="16" rx="1"/>'),
 playall: icon('playall','<path d="M3 6h11M3 12h7M3 18h7"/><path d="M15 10l6 4-6 4z"/>'),
 retry: icon('retry','<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>'),
 plus: icon('plus','<path d="M5 12h14M12 5v14"/>'),
 refresh: icon('refresh','<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>'),
 send: icon('send','<path d="M14.54 21.69a.5.5 0 0 0 .94-.03l6.5-19a.5.5 0 0 0-.64-.64l-19 6.5a.5.5 0 0 0-.03.94l7.93 3.18a2 2 0 0 1 1.11 1.11z"/><path d="M21.85 2.15 10.91 13.09"/>'),
 clip: icon('clip','<path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48"/>'),
 copy: icon('copy','<rect x="8" y="8" width="14" height="14" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>'),
 pencil: icon('pencil','<path d="M21.17 6.81a1 1 0 0 0-3.99-3.99L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z"/>'),
 trash: icon('trash','<path d="M3 6h18M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/>'),
 x: icon('x','<path d="M18 6 6 18M6 6l12 12"/>'),
 code: icon('code','<path d="m16 18 6-6-6-6M8 6l-6 6 6 6"/>'),
 zap: icon('zap','<path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/>'),
 link: icon('link','<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>'),
 key: icon('key','<circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6M15.5 7.5l3 3L22 7l-3-3"/>'),
 power: icon('power','<path d="M12 2v10M18.4 6.6a9 9 0 1 1-12.77.04"/>'),
 filter: icon('filter','<path d="M22 3H2l8 9.46V19l4 2v-8.54z"/>'),
 checkcheck: icon('checkcheck','<path d="M18 6 7 17l-5-5M22 10l-7.5 7.5L13 16"/>'),
 reply: icon('reply','<path d="M9 17l-5-5 5-5M20 18v-2a4 4 0 0 0-4-4H4"/>'),
 expand: icon('expand','<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/>'),
 collapse: icon('collapse','<path d="M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7"/>'),
 panel: icon('panel','<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M15 3v18"/>'),
 down: icon('down','<path d="m6 9 6 6 6-6"/>'),
 newchat: icon('newchat','<path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.375 2.625a1 1 0 0 1 3 3l-9.013 9.014a2 2 0 0 1-.853.505l-2.873.84a.5.5 0 0 1-.62-.62l.84-2.873a2 2 0 0 1 .506-.852z"/>'),
 bell: icon('bell','<path d="M10.268 21a2 2 0 0 0 3.464 0M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"/>'),
 alert: icon('alert','<circle cx="12" cy="12" r="10"/><path d="M12 8v4M12 16h.01"/>'),
 check: icon('check','<path d="M20 6 9 17l-5-5"/>'),
 list: icon('list','<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/>'),
 layers: icon('layers','<path d="m12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83z"/><path d="m22 17.65-9.17 4.16a2 2 0 0 1-1.66 0L2 17.65M22 12.65l-9.17 4.16a2 2 0 0 1-1.66 0L2 12.65"/>'),
 users: icon('users','<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/><circle cx="9" cy="7" r="4"/>'),
 cpu: icon('cpu','<rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6" rx="1"/><path d="M9 1v3M15 1v3M9 20v3M15 20v3M20 9h3M20 14h3M1 9h3M1 14h3"/>'),
 graph: icon('graph','<circle cx="12" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><circle cx="18" cy="6" r="3"/><path d="M18 9v2c0 .6-.4 1-1 1H7c-.6 0-1-.4-1-1V9M12 12v3"/>'),
 more: icon('more','<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>'),
 folder: icon('folder','<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>'),
 board: icon('board','<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M9 3v18M15 3v18"/>'),
 chat: icon('chat','<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>'),
 chart: icon('chart','<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="m19 9-5 5-4-4-3 3"/>'),
 compare: icon('compare','<path d="M12 3v18M7 21h10M3 7h18M6 7l-3 7a3 3 0 0 0 6 0zM18 7l-3 7a3 3 0 0 0 6 0z"/>'),
 settings: icon('settings','<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>'),
 search: icon('search','<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>'),
 spinner: icon('spinner','<path d="M21 12a9 9 0 1 1-6.22-8.56"/>'),
 moon: icon('moon','<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>'),
};
export const chevron = folded => `<span class="chevron ${folded?'folded':''}">${icons.down}</span>`;
export const smallButton = (text,attrs='') => `<button ${attrs.includes('class="')?attrs.replace('class="','class="small-label '):'class="small-label" '+attrs}>${esc(text)}</button>`;
// sourceParts splits a server cut note from the text that actually arrived.
export function sourceParts(text) {
 const raw=String(text??''), mark=raw.match(/… (\d+)자 더 \(원문 보기\)$/);
 if(!mark)return {text:raw,cut:0};
 const kept=raw.slice(0,mark.index);
 return {text:kept,cut:[...kept].length};
}
export function sourceBox(text,wrap=true,kind='') {
 const part=sourceParts(text);
 const cut=part.cut?`<p class="source-cut callout">${icons.alert}<span>원문이 ${part.cut}자에서 잘렸습니다</span></p>`:'';
 return `<div class="source-box${wrap?'':' source-code'}"${kind?` data-source="${esc(kind)}"`:''}><button type="button" class="icon-btn source-copy" aria-label="원문 복사">${icons.copy}</button><pre data-user class="source-text">${esc(part.text)}</pre></div>${cut}`;
}
export function confirmAssistantUndo(turn,button,action,refresh) {
 const dialog=document.createElement('dialog');dialog.className='assistant-confirm';
 dialog.innerHTML=dialogShell({title:'파일 되돌리기',note:'이 턴이 바꾼 파일을 되돌릴까요? 뒤에 바뀐 파일은 건너뜁니다.',body:`<ul>${turn.undo.map(path=>`<li><code data-user>${esc(path)}</code></li>`).join('')}</ul><p class="error-text" role="alert"></p>`,confirm:'되돌리기'});
 // These controls belong to this view, not the controller's write dispatcher.
 for(const node of dialog.querySelectorAll('[data-action]')){node.setAttribute('data-assistant-confirm',node.dataset.action);node.removeAttribute('data-action');}
 document.body.append(dialog);dialog.addEventListener('close',()=>{dialog.remove();if(button.isConnected)button.focus();});
 dialog.querySelector('[data-assistant-confirm="dialog-cancel"]').onclick=()=>dialog.close();
 dialog.querySelector('[data-assistant-confirm="dialog-confirm"]').onclick=async event=>{
  event.target.disabled=true;
  try {await action();dialog.close();await refresh();}
  catch(error){dialog.querySelector('.error-text').textContent=error.message;event.target.disabled=false;}
 };
 dialog.showModal();
}
export function assistantTurn(t) {
 const code=value=>`<div class="source-box"><button type="button" class="icon-btn source-copy" aria-label="원문 복사">${icons.copy}</button><pre class="source-text"><code data-user>${esc(value)}</code></pre></div>`;
 const json=value=>JSON.stringify(value,null,2);
 const labels={allow:'이번 승인',always:'항상 허용',deny:'거부',expired:'만료 · 실행하지 않음'};
 const asks=(t.asks||[]).map(({run,request:a,status})=>{
  if(status!=='pending')return `<p data-ask-result>${esc(labels[status]||status)}</p>`;
  const kind=a.kind==='run'?'명령':a.kind==='send'?'MCP':a.tool==='edit_file'?'고치기':a.tool==='delete_file'?'지우기':a.exists?'덮어쓰기':'만들기';
  const input=a.kind==='run'?`argv ${json(a.argv)}\ncwd ${a.cwd||''}\noutside ${a.outside}`:a.kind==='send'?`${a.tool}\n${a.input}`:`${kind}\n${a.path}\n${a.bytes} 바이트\n${a.tool==='edit_file'?`old:\n${a.old??''}\nnew:\n${a.new??''}`:a.preview||''}`;
  return `<section class="assistant-ask" data-ask-run="${run}" data-ask-seq="${a.seq}"><h3>🔐 승인 요청 <span data-ask-until="${esc(new Date(Date.parse(a.at)+600000).toISOString())}"></span></h3><p>${kind}${a.outside?' · 샌드박스 밖':''}</p>${code(input)}<p data-user class="assistant-reason">${esc(a.reason)}</p>${a.rule?`<p>항상 허용 규칙</p>${code(json(a.rule))}`:''}${a.kind==='run'?'<p>웹에서 내용을 받는 명령(curl 등)은 항상 허용하지 마세요.</p>':''}<div class="assistant-actions">${['allow',...(a.rule?['always']:[]),'deny'].map(d=>smallButton(d==='allow'?'승인':d==='always'?'항상 허용':'거부',`data-assistant-decision="${d}"`)).join('')}</div><p class="error-text" role="status"></p></section>`;
 }).join('');
 const blocked=(t.blocked||[]).map(b=>`<details class="assistant-blocked"><summary>⚠ 주입 의심 표시: <span data-user>${esc(b.source)}</span></summary>${code(b.text)}</details>`).join('');
 return asks+blocked+(t.undo?.length?smallButton('되돌리기',`data-assistant-undo="${t.id}"`):'')+(t.undo_result?`<p data-user class="assistant-result">${esc(t.undo_result)}</p>`:'');
}

// projectMenu is the row's add/remove/rename menu. Busy comes from the list; the
// screen does not decide it again. Rename stays available while the project runs.
export function projectMenu(p) {
 const busy=p.busy||'', block=busy?` disabled title="${esc(busy)}"`:'';
 const item=(action,label,extra='')=>`<button type="button" role="menuitem" data-action="${action}" data-name="${esc(p.name)}" data-path="${esc(p.path||'')}"${extra}>${label}</button>`;
 return `<span class="project-row-menu"><button type="button" class="icon-btn" data-action="project-menu" aria-label="프로젝트 메뉴" aria-haspopup="menu" aria-expanded="false">${icons.more}</button><div class="row-menu" popover="auto" role="menu">${item('project-rename','이름 수정')}${item('project-move','디렉터리 바꾸기',block)}${item('project-remove','제거',block)}</div></span>`;
}
export function projectForm(kind, values={}) {
 const name=kind==='move'?'':`<label>이름<input id="project-name" aria-label="이름" value="${esc(values.name||'')}"></label>`;
 const path=kind==='rename'?'':`<label>경로<input id="project-path" aria-label="경로" required autofocus value="${esc(values.path||'')}"></label>`;
 const start=kind==='rename'?'':`<p id="project-status" role="status"></p><div id="project-start" hidden><label><input type="radio" name="project-start" value="init" checked> 새 저장소</label><label><input type="radio" name="project-start" value="clone"> 저장소 주소에서 가져오기</label><label id="project-clone-row" hidden>주소<input id="project-clone" aria-label="저장소 주소"></label></div><p id="project-actions"></p>`;
 return name+path+start+'<p id="project-error" class="error-text" role="alert"></p>';
}
export function dialogShell({title,note='',body='',cancel='취소',confirm='',cancelAction='dialog-cancel',confirmAction='dialog-confirm'}) {
 const ok=confirm?`<button type="button" class="btn-accent" data-action="${esc(confirmAction)}">${esc(confirm)}</button>`:'';
 return `<h2>${esc(title)}</h2>${note?`<p class="dialog-note">${esc(note)}</p>`:''}<div class="dialog-body">${body}</div><div class="dialog-actions"><button type="button" data-action="${esc(cancelAction)}">${esc(cancel)}</button>${ok}</div>`;
}
// One tooltip in the top layer serves dynamically rendered controls as well.
export function bindTips(doc) {
 const win=doc.defaultView;
 if(!win?.MutationObserver)return;
 const tip=doc.createElement('div');tip.id='control-tip';tip.className='control-tip';tip.setAttribute('role','tooltip');tip.setAttribute('popover','manual');doc.body.append(tip);
 let target=null,timer=null,pending=null;
 const label=el=>el.getAttribute('aria-label')||el.dataset.tip||el.getAttribute('title')||'';
 function prepare(el,attribute='') {
  if(!el.matches('button,[data-tip]'))return;
  const iconOnly=el.matches('button')&&(el.classList.contains('icon-btn')||el.querySelector('svg')&&!el.textContent.trim()),name=attribute==='data-tip'&&el.dataset.tip?el.dataset.tip:label(el),description=el.getAttribute('title');
  if(iconOnly){
   el.classList.add('icon-btn');el.removeAttribute('title');
   if(description&&description!==name)el.setAttribute('aria-description',description);
  }
  if(iconOnly||el.hasAttribute('data-tip')){
   if(name&&el.getAttribute('aria-label')!==name)el.setAttribute('aria-label',name);
   if(el.dataset.tip!==name)el.dataset.tip=name;
   if(!el.matches('button,a[href],input,select,textarea,[tabindex]'))el.setAttribute('tabindex','0');
  }
 }
 function hide() {
  clearTimeout(timer);timer=null;pending=null;
  if(target){const ids=(target.getAttribute('aria-describedby')||'').split(' ').filter(id=>id&&id!==tip.id);if(ids.length)target.setAttribute('aria-describedby',ids.join(' '));else target.removeAttribute('aria-describedby');}
  target=null;if(tip.matches(':popover-open'))tip.hidePopover();
 }
 function show(el) {
  hide();if(!el.isConnected||!label(el))return;target=el;
  const text=label(el),shortcut=/(\([^()]+\))$/.exec(text);
  tip.replaceChildren(doc.createTextNode(shortcut?text.slice(0,shortcut.index):text));
  if(shortcut){const key=doc.createElement('kbd');key.textContent=shortcut[1];tip.append(key);}
  el.setAttribute('aria-describedby',[(el.getAttribute('aria-describedby')||''),tip.id].filter(Boolean).join(' '));
  tip.showPopover();const r=el.getBoundingClientRect(),box=tip.getBoundingClientRect();
  tip.style.left=Math.max(4,Math.min(win.innerWidth-box.width-4,r.left+(r.width-box.width)/2))+'px';
  tip.style.top=Math.max(4,Math.min(win.innerHeight-box.height-4,r.top>=box.height+10?r.top-box.height-6:r.bottom+6))+'px';
 }
 const control=event=>event.target.closest('button.icon-btn,[data-tip]');
 doc.querySelectorAll('button,[data-tip]').forEach(prepare);
 new win.MutationObserver(records=>{
  records=records.filter(record=>!tip.contains(record.target));
  if(!records.length)return;
  for(const record of records){
   if(record.type==='attributes')prepare(record.target,record.attributeName);
   for(const node of record.addedNodes||[])if(node.nodeType===1){prepare(node);node.querySelectorAll('button,[data-tip]').forEach(prepare);}
  }
  if(target&&(!target.isConnected||target.hidden))hide();
  else if(target&&tip.textContent!==label(target))show(target);
 }).observe(doc.body,{childList:true,subtree:true,attributes:true,attributeFilter:['aria-label','title','data-tip','hidden']});
 doc.addEventListener('pointerover',event=>{const el=control(event);if(!el||el.contains(event.relatedTarget))return;hide();pending=el;timer=win.setTimeout(()=>{pending=null;show(el);},300);});
 doc.addEventListener('pointerout',event=>{const el=control(event);if(el&&(el===target||el===pending)&&!el.contains(event.relatedTarget))hide();});
 doc.addEventListener('focusin',event=>{const el=control(event);if(el)show(el);else if(target)hide();});
 doc.addEventListener('focusout',event=>{const el=event.target.closest?.('button.icon-btn,[data-tip]');if(el&&(el===target||el===pending))hide();});
 doc.addEventListener('pointerdown',event=>{if(target||pending)hide();});
 // Reading a timestamp must not activate its surrounding row, link or button.
 doc.addEventListener('click',event=>{const el=event.target.closest('time[data-tip]');if(el){event.preventDefault();event.stopPropagation();el.focus();show(el);}},true);
 doc.addEventListener('keydown',event=>{if(event.key==='Escape'&&(target||pending))hide();});
 // A reflow while the pointer is still entering must not cancel the delay.
 const hideShown=()=>{if(target)hide();};
 doc.addEventListener('scroll',hideShown,true);win.addEventListener('resize',hideShown);
}
export const statusNames={pending:'대기',ready:'대기',running:'실행 중',blocked:'막힘',done:'완료',paused:'일시정지',closed:'닫힘',stopped:'정지',succeeded:'완료',failed:'실패',cancelled:'취소됨',completed:'완료',interrupted:'중단됨',open:'열림',draining:'정지 중',starting:'시작 중',idle:'대기'};
export const roleNames={designer:'설계자',implementer:'구현자',reviewer:'검토자',maestro:'조율자',briefer:'보고자',curator:'정리자',retro:'회고자'};
export const stageNames={implement:'구현',review:'검토',gate:'Gate',merge:'병합',goal_review:'Goal 리뷰',design:'설계',design_review:'설계 검토',prepare:'준비',capture:'후보 기록',release:'배포',brief:'보고',curate:'정리',retro:'회고',maestro:'조율'};
export const executionNames={unselected:'미선택',waiting:'실행 대기',paused:'일시정지',active:'실행 중',stopping:'일시정지 중'};
export const statusName=value=>statusNames[value]||value;
export const roleName=value=>roleNames[value]||value;
export const taskStatuses=['running','paused','blocked','pending','done','closed'];
export const stageName=value=>stageNames[value]||value;
export const executionName=value=>executionNames[value]||value;
export const progress=(total,done)=>`전체 ${total} / 완료 ${done}`;
export const processText=(attempt,round)=>`시도 ${attempt??'—'} · 검토 ${round??0}회차`;
// Translate only the generated prefix; gate commands/paths after it stay verbatim.
export function runHeading(header) {
 return String(header||'').replace(/^(run \d+ )(.+)\/a(\d+)\/(\w+)(?:-r(\d+))? \[(\w+)\]/,(_,prefix,path,attempt,stage,round,status)=>prefix+path+' · '+stageName(stage)+' · '+processText(attempt,round)+' ['+statusName(status)+']').replace(/^(병합 tree gate · run \d+ )\[(\w+)\]/,(_,prefix,status)=>prefix+'['+statusName(status)+']');
}
const stageRoles={implement:'구현자',review:'검토자',design:'설계자',design_review:'검토자',brief:'보고자',curate:'정리자',retro:'회고자',maestro:'조율자',goal_review:'검토자',gate:'Gate',merge:'조율자',watch:'감시'};
export const runRole=stage=>stageRoles[stage]||stageName(stage);
export function runMeta(header) {
 const text=String(header||''), main=text.match(/^run \d+ .+\/a\d+\/(\w+)(?:-r(\d+))? \[\w+\](.*)$/);
 if(main)return {role:runRole(main[1]),round:main[2]?`${main[2]}회차`:'',extra:main[3]||''};
 const gate=text.match(/^병합 tree gate · run \d+ \[\w+\](.*)$/);
 if(gate)return {role:'Gate',round:'',extra:gate[1]||''};
 return {role:runHeading(text),round:'',extra:''};
}
export const empty = (text,next='') => {
 const links={
  projects:'<a href="/projects">프로젝트 보기</a>',
  filter:'<button type="button" data-clear-filter>필터 지우기</button>',
  'compare-new':'<button type="button" data-action="compare-new">비교 만들기</button>',
  'goal-add':'<button type="button" data-action="goal-add">Goal 추가</button>'
 };
 return `<div class="empty">${esc(text)} ${links[next]||''}</div>`;
};
export const skeleton = () => '<div class="skeleton" aria-label="불러오는 중">'+ '<div></div>'.repeat(3)+'</div>';
export function stale(at,error) {
 const known=!!at && !String(at).startsWith('0001') && Number.isFinite(Date.parse(at));
 const minutes=known?Math.max(0,Math.floor((Date.now()-Date.parse(at))/60000)):NaN;
 return `<span class="stale" tabindex="0" data-tip="${esc(String(error).split('\n')[0])}">${icons.alert}${known?`마지막 확인 ${minutes}분 전`:'관측 없음'}</span>`;
}
export const taskStatus = t => t.execution?.active?'running':t.status==='ready'?'pending':t.status;
export const badge = (status,label) => {
 status=taskStatus({status});
 return `<span class="badge ${esc(status)}">${esc(label??statusName(status))}</span>`;
};
export const pendingButton = (text, title='다음 단계에서 연결할 쓰기 동작') => `<button disabled title="${esc(title)}">${esc(text)}</button>`;
export const actionButton = (text, action, attrs='') => {
 const all=`data-action="${esc(action)}" ${attrs}`;
 const icon=action==='provider-disconnect'?(text==='키 삭제'?'trash':'x'):action==='judge-delete'?'trash':action==='role-add'?'plus':action==='accounts-refresh'||action==='models-refresh'?'refresh':'';
 if(icon)return `<button type="button" class="icon-btn" aria-label="${esc(text)}" data-tip="${esc(text)}" ${all.replace(/class="[^"]*"/g,'')}>${icons[icon]}</button>`;
 return attrs.includes('role="menuitem"')||['account-cancel','approve-command','goal-close','judge-delete','provider-disconnect','telegram-unbind','provider-key','judge-key','telegram-token'].includes(action)?`<button ${all}>${esc(text)}</button>`:smallButton(text,all);
};
export const relative = (value,now=Date.now()) => {
 const seconds = Math.floor((now-Date.parse(value))/1000);
 if (!Number.isFinite(seconds) || String(value).startsWith('0001')) return '관측 없음';
 const ahead = seconds < 0, abs = Math.abs(seconds), tail = ahead ? '후' : '전';
 if (abs < 60) return ahead ? '1분 이내 후' : '방금';
 if (abs < 3600) return `${Math.floor(abs/60)}분 ${tail}`;
 if (abs < 86400) {
  const hours = Math.floor(abs/3600), minutes = Math.floor((abs%3600)/60);
  return (minutes ? `${hours}시간 ${minutes}분` : `${hours}시간`) + ` ${tail}`;
 }
 const days = Math.floor(abs/86400), hours = Math.floor((abs%86400)/3600);
 return (hours ? `${days}일 ${hours}시간` : `${days}일`) + ` ${tail}`;
};
const pad = value => String(value).padStart(2,'0');
function dateAt(at) {
 if (!at || String(at).startsWith('0001')) return null;
 const date=new Date(at);
 return Number.isFinite(date.getTime())?date:null;
}
const hourMinute = date => `${pad(date.getHours())}:${pad(date.getMinutes())}`;
export function clock(at) {
 const date=dateAt(at);
 return date?`${hourMinute(date)}:${pad(date.getSeconds())}`:'—';
}
export function stamp(at) {
 const date=dateAt(at);
 if(!date)return '—';
 const kst=new Date(date.getTime()+9*3600000);
 return `${String(kst.getUTCFullYear()).padStart(4,'0')}-${pad(kst.getUTCMonth()+1)}-${pad(kst.getUTCDate())} ${pad(kst.getUTCHours())}:${pad(kst.getUTCMinutes())} KST`;
}
export const doneTime=(at,now=new Date())=>dateAt(at)?relative(at,Number(now)):'—';
export function timeTag(at,now=Date.now(),text) {
 const date=dateAt(at);
 return date?`<time datetime="${esc(date.toISOString())}" tabindex="0" data-tip="${esc(stamp(at))}">${esc(text??relative(at,now))}</time>`:'—';
}
export const resetText=(at,now=Date.now())=>dateAt(at)?Date.parse(at)<=now?'리셋 지남':relative(at,now):'—';
export const goalKey = g => (g.project?g.project+'/':'')+(g.goal||g.id);
export const taskKey = t => `${t.project?t.project+'/':''}${t.goal}/${t.id}`;
export function taskLabel(task, withTitle=true) {
 const number = task.seq ? `T-${task.seq}` : task.id;
 return withTitle ? `${number} | ${task.title}` : number;
}
export function goalLabel(goal, withTitle=false) {
 const number = goal.seq ? `G-${goal.seq}` : goal.id;
 return withTitle ? `${number} | ${goal.title}` : number;
}
export const taskLink = (task, withTitle=true) => `<button data-user data-task="${esc(taskKey(task))}" title="${esc(taskLabel(task))}">${esc(taskLabel(task,withTitle))}</button>`;
const clipped = (text, cls='',user=true) => `<span ${user?'data-user ':''} class="clip ${cls}" title="${esc(text)}" data-tip="${esc(text)}"${cls==='full-title'?' tabindex="0"':''}>${esc(text)}</span>`;
function goalCell(t) {
 return `<span class="goal-number"><span class="mono muted">${esc(goalLabel({seq:t.goal_seq,id:t.goal}))}</span>${clipped(t.goal_title,'full-title')}${t.closed?badge('closed'):''}</span>`;
}
function taskID(t,project='') {
 return `<td data-col="id" class="mono muted">${project?`<span class="row-project">${esc(project)}</span> · `:''}${esc(taskLabel(t,false))}</td>`;
}
function taskCell(t) {
 return clipped(t.title,'full-title');
}
export function boardTable(order={}) {
 return tableFrame('board','board','',{...order,arrow:icons.down,filterIcon:icons.filter})+'<p id="board-result" role="status" hidden></p><div id="board-empty" hidden></div>';
}
export function groupRow(status,count,collapsed,columns,paused=0,selected='',action=null) {
 const chips=status==='running' && (paused || selected)?['running','paused'].map(value=>`<button class="small-label" data-running-chip="${value}" aria-pressed="${selected===value}">${statusName(value)} ${value==='paused'?paused:count-paused}</button>`).join(''):'';
 const button=`<button data-group="${status}" aria-expanded="${!collapsed}">${chevron(collapsed)}<i class="dot ${status}"></i><strong>${statusName(status)}</strong><span class="count">${count}</span></button>`;
 // The group's bulk action is a sibling of the fold and the chips, never one of their children.
 const run=action?`<button type="button" class="small-label group-run" data-action="group-execution" data-group-action="${esc(action.status)}" aria-label="${esc(action.name+(action.busy?' 요청 중…':''))}" title="${esc(action.title)}" ${action.disabled?'disabled':''} ${action.busy?'aria-busy="true"':''}>${esc(action.label)}</button>`:'';
 return `<td colspan="${columns}">${chips||run?`<div class="status-group-head">${button}${chips}${run}</div>`:button}</td>`;
}
// The dialog shows the list frozen when its header button was pressed, once per project (§18.5).
export function groupConfirm(action,groups,blocked=[]) {
 const count=groups.reduce((total,group)=>total+group.tasks.length,0), stop=action==='stop';
 const note=`${stop?'일시정지':'시작'}할 Task ${count}개를 확인하세요. `+(stop?'Task만 일시정지하며 엔진과 자동시작은 끄지 않습니다.':'필터 밖의 필요한 미완료 선행 Task도 함께 시작합니다.');
 const body=groups.map(group=>`<p><strong data-user>${esc(group.name)}</strong> ${group.tasks.length}개 <span class="muted mono">${esc(group.tasks.join(', '))}</span></p>`).join('');
 const reason=blocked.length?`<p class="error-text" role="alert">${blocked.map(item=>esc(item.name+' '+item.task+' · '+item.reason)).join('<br>')}</p>`:'';
 return {note,body:body+reason};
}
export const taskEnded = t => t.status==='done' || (t.status==='blocked' && (t.blocked_reason||'').startsWith('closed: '));
function heldRun(t,control,engine) {
 if(!control)return false;
 t={...t,project:''};
 return t.status==='running' && (engine==='stopped' || !t.stage && (control.mode==='stopped' || control.mode==='until' && !(control.scope||[]).includes(taskKey(t))));
}
function rowActions(t,control,engine) {
 if(taskEnded(t))return '';
 if(t.status==='blocked')return (t.execution?.selected?untilButton(t,control,engine):'')+actionButton('재시도','retry',`data-retry-ref="${esc(t.goal+'/'+t.id)}" data-source="${esc(t.project||'')}"`);
 return untilButton(t,control,engine);
}
// The old run-scope control belongs to one project and the console receives that
// project's mode, target and engine only for its own project. Another project's rows
// leave this control to the per-project engine task instead of guessing one.
function untilButton(t,control,engine) {
 if(t.execution)return taskExecution(t,true);
 if(!control || taskEnded(t))return '';
 t={...t,project:''};
 const key=taskKey(t), pressed=control.target===key, name=taskLabel(t,false);
 const label=engine==='stopped' || ['stopped','draining'].includes(control.mode)?'여기까지 실행':control.mode==='until' && !(control.scope||[]).includes(key)?'여기까지로 변경':'여기까지만 실행';
 const title=pressed?'여기까지 실행 중':label==='여기까지 실행'?`${name}까지 실행`:label==='여기까지로 변경'?`실행 범위를 ${name}까지로 변경`:`${name}까지만 실행하고 멈춤`;
 return `<button class="small-label until" data-action="run-until" data-target="${esc(key)}" data-seq="${t.seq}" aria-label="${label}" aria-pressed="${pressed}" title="${esc(title)}">${label}</button>`;
}
export function taskExecution(t,compact=false) {
 if(!t.execution || taskEnded(t) || t.closed || t.goal.startsWith('theora-'))return '';
 const x=t.execution, waiting=!!t.execution_busy && !x.stopping;
 // A waiting button keeps the clicked action, so its label and place do not change before the row catches up.
 const action=waiting?t.execution_pending:x.selected?'stop':'start';
 const label=x.stopping?'일시정지 중…':action==='stop'?'일시정지':'시작';
 const name=[t.project_name||t.project,t.goal_title||t.goal,taskLabel(t),waiting?label+' 요청 중…':label].filter(Boolean).join(' · ');
 const disabled=x.stopping || t.execution_busy || !t.execution_control?.available || t.status==='blocked' && !x.selected;
 const note=x.stopping?'일시정지 확인 대기':disabled && !waiting?'실행 제어 불가':'';
 const reason=note?`<small class="muted" data-tip="${esc(note)}">${esc(note)}</small>`:'';
 const icon=waiting?'spinner':action==='start'?'play':'pause';
 return `<span class="task-execution"><button type="button" data-user data-app-label="${esc(label)}" class="${compact?'icon-btn execution-icon'+(action==='start'?' btn-accent':''):'small-label'}" ${compact?`data-icon="${icon}"`:''} data-action="task-execution" data-execution-key="${esc(taskKey(t))}" data-execution-action="${action}" aria-label="${esc(name)}" aria-description="${action==='start'?'이 Task와 필요한 미완료 선행 Task를 시작합니다. 상세 개요에서 범위를 확인하세요.':'이 Task만 일시정지합니다. 함께 시작한 선행 Task는 계속합니다.'}" ${compact?'':`title="${action==='start'?'이 Task와 필요한 미완료 선행 Task를 시작합니다. 상세 개요에서 범위를 확인하세요.':'이 Task만 일시정지합니다. 함께 시작한 선행 Task는 계속합니다.'}"`} ${disabled?'disabled':''} ${x.stopping||t.execution_busy?'aria-busy="true"':''}>${compact?icons[icon]:label}</button>${reason}${t.execution_error?`<small class="error-text" role="status" data-tip="${esc(t.execution_error)}">${esc(t.execution_error)}</small>`:''}</span>`;
}
export function bulkExecution(t,auto=false,compact=false) {
 if(t?.execution_control?.contract!==1)return '';
 const scope=t.execution_scope, label=scope==='goal'?'Goal':'프로젝트';
 const attrs=`data-action="bulk-execution" data-execution-scope="${scope}" data-execution-source="${esc(t.project)}" data-target="${esc(t.goal||'')}"`;
 const button=(action,text,extra='')=>{const busy=!!t.execution_busy && t.execution_pending===action, icon=busy?'spinner':action==='start'?'playall':'pause';
  return `<button type="button" data-user data-app-label="${esc(text)}" class="${compact&&action!=='auto'?'icon-btn execution-icon'+(action==='start'?' btn-accent':''):'small-label'}" ${compact&&action!=='auto'?`data-icon="${icon}"`:''} ${attrs} data-execution-key="${esc(t.execution_key+'/'+action)}" data-execution-action="${action}" aria-label="${esc(t.execution_name+' · '+text+(busy?' 요청 중…':''))}" ${t.execution_busy||!t.execution_control.available?'disabled':''} ${busy?'aria-busy="true"':''} ${compact&&action!=='auto'?extra.replace('title=','aria-description='):extra}>${compact&&action!=='auto'?icons[icon]:text}</button>`;};
 return `<span class="bulk-execution" aria-label="${esc(t.execution_name)}">${button('start','전체 시작',`title="전체 시작 · 검색과 무관하게 요청 시점의 ${label} Task 전체와 필요한 미완료 선행을 시작합니다."`)}${button('stop','전체 일시정지',`title="전체 일시정지 · 이 ${label}의 Task 전체를 일시정지합니다.${scope==='project'?' 자동시작도 OFF로 바꿉니다.':''}"`)}${auto?button('auto','자동시작 '+(t.execution_control.auto_start?'ON':'OFF'),`aria-pressed="${!!t.execution_control.auto_start}" title="기본 OFF · ON 이후 새 등록만 포함 (기존 작업 소급 시작 안 함)"`):''}${t.execution_error?`<small class="error-text" role="status">${esc(t.execution_error)}</small>`:''}</span>`;
}
export function taskRow(t, tasks, control=null, engine='running', project='') {
 const hint=taskHint(t,tasks,control,engine);
 return `${taskID(t,project)}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="goal">${goalCell(t)}</td><td data-col="stage">${clipped(hint,'subtext',t.status==='blocked')}</td><td data-col="actions"><span class="row-actions">${rowActions(t,control,engine)}</span></td>`;
}
function refLabel(dep, t) {
 if(!dep)return '';
 return dep.goal===t.goal?taskLabel(dep,false):`G-${dep.goal_seq} T-${dep.seq}`;
}
export function taskHint(t,tasks=[],control=null,engine='running') {
 if(t.status==='done')return '';
 const refs=ids=>ids.map(id=>refLabel(tasks.find(dep=>dep.project===t.project && dep.goal+'/'+dep.id===(id.includes('/')?id:t.goal+'/'+id)),t)||id).join(', ');
 const blocked=(t.blocked_reason||'').replace(/^needs_input: /,'').split('\n')[0];
 if(t.execution) {
  const x=t.execution;
  if(x.stopping)return executionName('stopping')+' · 중단·정리 확인 대기';
  if(x.active)return (stageName(t.stage)||statusName('running'))+' · '+processText(t.attempt,t.round);
  if(t.status==='blocked')return blocked;
  if(t.waits?.length)return '파일 대기: '+t.waits.join(', ');
  const waiting=x.selected?executionName('waiting'):'시작 대기';
  if(t.status==='paused')return statusName('paused')+' · '+waiting;
  return waiting+(t.status==='pending'?' · 선행 대기: '+refs(t.deps||[]):'');
 }
 if(t.goal_stopped && ['pending','ready'].includes(t.status))return 'Goal 종료됨 · Goal을 시작하면 진행';
 if(heldRun(t,control,engine))return '멈춤 · 시작하면 이어 감';
 if(t.status==='blocked')return blocked;
 if(t.status==='running')return (stageName(t.stage)||'단계 대기')+' · '+processText(t.attempt,t.round);
 if(t.status==='pending')return '선행 대기: '+refs(t.deps||[]);
 if(t.status==='ready' && t.waits?.length)return '파일 대기: '+refs(t.waits);
 return '';
}
export function detailFacts(task) {
  const context=[task.project_name?esc(task.project_name):'',`<span class="mono">${esc(goalLabel({seq:task.goal_seq,id:task.goal}))}</span>`,esc(task.goal_title)].filter(Boolean).join(' · ');
  const hash=task.merged_commit||'', status=taskStatus(task);
  const done=task.status==='done'?`<p class="detail-done muted"><span class="mono" title="${esc(hash)}">Commit ${esc(hash.slice(0,12)||'—')}</span><span> 완료 ${timeTag(task.updated_at)}</span></p>`:'';
  return `<div data-user class="detail-context">${context}</div><div class="detail-title-line"><h2 data-user class="detail-title">${esc(task.title||taskLabel(task))}</h2><span class="mono muted">${esc(taskLabel(task,false))}</span></div><div class="detail-state"><span class="status-tag ${esc(status)}">${esc(statusName(status))}</span><span>${processText(task.attempt,task.round)}</span></div>${done}`;
}
export function detailActions(task) {
  const run=(task.status!=='blocked'||task.execution?.selected)?taskExecution(task,true):'';
  return run+(task.status==='blocked'?actionButton('재시도','retry',`data-source="${esc(task.project||'')}"`):'');
}
export function goalBoardTable(order={}) {
 return tableFrame('goals','goal-board','',{...order,arrow:icons.down,filterIcon:icons.filter})+'<div id="goal-empty" hidden></div>';
}
function goalWaitChips(waits,goals,dep='선행 G-',touches='파일 대기 G-') {
 return (waits||[]).map(w=>{const g=goals.find(g=>g.id===w.goal);return `<span class="chip goal-wait" title="${esc(g?goalLabel(g,true):`G-${w.seq}`)}">${esc(w.kind==='dep'?dep:touches)}${esc(w.seq)}</span>`;}).join('');
}
export function goalGroup(g,folded,goals=[],goalPending=null) {
 const caption=[g.project_name,goalLabel(g,true)].filter(Boolean).join(' · ');
 const chip=g.stopped?'<span class="chip">종료됨</span>':'';
 const pending=goalPending?.goal===g.id?goalPending.action:'', start=pending?pending==='goal-start':g.stopped;
 const label=pending?(start?'시작 중…':'종료 중…'):(start?'시작':'종료');
 const action=g.execution?.contract===1?(['done','closed'].includes(g.status)?'':bulkExecution(g.execution_ui,false,true)):['done','closed'].includes(g.status)?'':`<button data-user data-app-label="${esc(label)}" class="goal-stop icon-btn execution-icon ${start?'btn-accent':''}" aria-label="${esc([g.project_name,goalLabel(g,true),label].filter(Boolean).join(' · '))}" aria-description="${start?'이 Goal의 새 Task를 시작합니다.':'이 Goal의 새 Task를 시작하지 않습니다. 진행 중인 attempt는 끝까지 갑니다.'}" data-icon="${start?'play':'square'}" data-action="goal-${start?'start':'stop'}" data-goal="${esc(g.id)}" data-source="${esc(g.project||'')}" ${pending?'disabled aria-busy="true"':''} >${icons[start?'play':'square']}</button>`;
 return `<tr class="group"><td colspan="${columnCount('goals')}"><div class="goal-group-actions"><button data-goal-group="${esc(goalKey(g))}" aria-expanded="${!folded}">${chevron(folded)}<strong data-user class="clip" data-tip="${esc(caption)}">${esc(caption)}</strong>${goalWaitChips(g.waits_for,goals.filter(peer=>peer.project===g.project),'선행 G-','파일 대기 G-')}${badge(g.status)}${chip}<span class="count">${progress(g.total,g.done)}</span></button>${action}</div></td></tr>`;
}
export function finishedGoals(count,folded) {
 return `<tr class="group"><td colspan="${columnCount('goals')}"><button data-goal-group="@finished" aria-expanded="${!folded}">${chevron(folded)} 끝난 Goal <span class="count">${count}개</span></button></td></tr>`;
}
export function goalTaskRow(t,tasks,control=null,engine='running') {
 const status=taskStatus(t);
 return `<tr data-task="${esc(taskKey(t))}" tabindex="0" role="button" aria-label="${esc(taskLabel(t)+' · '+statusName(status))}">${taskID(t)}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="status">${badge(status)}</td><td data-col="actions"><span class="row-actions">${rowActions(t,control,engine)}</span></td></tr>`;
}
export function taskMatches(t,q) {
 return `${t.project_name||''} ${t.goal} ${t.goal_title||''} ${taskLabel(t)} ${t.id} ${t.spec||''}`.toLowerCase().includes(q);
}
const graphRef = (t,id) => (t.project?t.project+'/':'')+(id.includes('/')?id:t.goal+'/'+id);
export function graphNodes(all,q='') {
 if(!q)return all;
 const goals=new Set(all.filter(t=>taskMatches(t,q)).map(t=>t.goal));
 const own=all.filter(t=>goals.has(t.goal));
 const refs=new Set(own.flatMap(t=>[...(t.links||[]),...(t.waits||[])].map(id=>graphRef(t,id))));
 return all.filter(t=>goals.has(t.goal) || refs.has(taskKey(t)));
}
export function graphGroups(nodes,goals,q='') {
 const byID=new Map(nodes.map(t=>[taskKey(t),t]));
 return goals.filter(g=>!['done','closed'].includes(g.status)).flatMap(g=>{
  const own=nodes.filter(t=>t.goal===g.id && t.project===g.project);
  if(!own.length || q && !own.some(t=>taskMatches(t,q)))return [];
  const refs=new Set(own.flatMap(t=>[...(t.links||[]),...(t.waits||[])].map(id=>graphRef(t,id))));
  const external=[...refs].map(id=>byID.get(id)).filter(t=>t && t.goal!==g.id);
  // References are leaves, never a recursive expansion of another Goal.
  return [{g,rows:[...own,...external.map(t=>({...t,links:[],waits:[]}))]}];
 });
}
export async function boardGraph(nodes,goals,q='',cache=new Map()) {
 const groups=graphGroups(nodes,goals,q);
 if(!groups.length)return empty(q?'일치하는 Task가 없습니다.':'열린 Goal이 없습니다.',q?'filter':'projects');
 return (await Promise.all(groups.map(({g,rows},index)=>graphGoal(rows,g,goals,q,index,cache)))).join('');
}
async function graphGoal(nodes,g,goals,q,index,cache) {
 const layout=await graphLayout(nodes,g,cache), {positions}=layout;
 const namespace=g.project?Array.from(g.project,c=>c.codePointAt(0).toString(16)).join('-')+'-':'';
 const routes=graphRoutes(layout), marker=`graph-arrow-${namespace}${index}`;
 const width=Math.max(layout.width,...routes.flatMap(e=>e.points.map(p=>p[0]+12)));
 const height=Math.max(layout.height,...routes.flatMap(e=>e.points.map(p=>p[1]+12)));
 let edges='', cards='';
 for(const e of routes) {
  if(e.wait) {
   edges+=`<path class="graph-edge wait" d="${e.d}" data-edge-source="${esc(taskKey(e.source.t))}" data-edge-target="${esc(taskKey(e.target.t))}"><title>파일 겹침</title></path>`;
   continue;
  }
  const edgeClass=`graph-edge${e.cross?' cross':''}${e.done?' done':''}`;
  // A solid final segment connects even a dashed cross-Goal line to its head.
  edges+=`<path class="${edgeClass}" d="${e.d}" data-edge-source="${esc(taskKey(e.source.t))}" data-edge-target="${esc(taskKey(e.target.t))}"/><path class="${edgeClass} tip" d="${e.tail}" data-edge-source="${esc(taskKey(e.source.t))}" data-edge-target="${esc(taskKey(e.target.t))}" marker-end="url(#${marker}-${e.tone})"/>`;
 }
 for(const p of positions.values()) {
  const t=p.t, status=taskStatus(t);
  const nodeClass=`class="graph-node${p.outside?' outside':''}${q && taskMatches(t,q)?' match':''}"`;
  const origin=goals.find(origin=>origin.id===t.goal);
  const label=p.outside?`G-${origin?.seq ?? t.goal_seq} · ${taskLabel(t,false)}`:taskLabel(t,false);
  const title=p.outside?`${origin?.title || t.goal_title || t.goal} · ${t.title}`:t.title;
  cards+=`<foreignObject x="${p.x}" y="${p.y}" width="${card.width}" height="${card.height}"><div ${nodeClass} data-task="${esc(taskKey(t))}" data-status="${esc(status)}" tabindex="0" role="button" aria-pressed="false" title="${esc(p.outside?label+' | '+title:taskLabel(t))}"><div class="graph-node-status"><i class="dot ${esc(status)}" aria-hidden="true"></i><span>${esc(statusName(status))}</span></div><div data-user class="mono muted clip">${esc(label)}</div>${clipped(title,'graph-node-title')}</div></foreignObject>`;
 }
 const markers=['normal','cross','done','highlight'].map(tone=>`<marker id="${marker}-${tone}" markerUnits="userSpaceOnUse" markerWidth="8" markerHeight="8" refX="8" refY="4" orient="auto"><path class="graph-arrow ${tone}" d="M 0 0 L 8 4 L 0 8 Z"/></marker>`).join('');
 const label=[g.project_name,goalLabel(g,true)].filter(Boolean).join(' · ');
 const heading=`<div class="graph-label"><span class="clip" title="${esc(label)}">${esc(label)}</span>${g.stopped?'<span class="chip">종료됨</span>':''}${goalWaitChips(g.waits_for,goals)}${bulkExecution(g.execution_ui,false,true)}</div>`;
 return `<section class="graph-goal" data-graph-goal="${esc(goalKey(g))}">${heading}<div class="graph-scroll" data-graph-scroll="${esc(goalKey(g))}"><svg width="${width}" height="${height}" aria-label="${esc(label)} Task 의존 그래프"><defs>${markers}</defs>${edges}<g class="graph-overlay" data-marker="${marker}-highlight" aria-hidden="true"></g>${cards}</svg></div></section>`;
}
export function eventChip(e) {
 let tone='tool';
 if(e.kind==='stage_start')tone='start';
 if(['model_request','model_response'].includes(e.kind))tone='model';
 if(e.kind==='note')tone='note';
 if(e.kind==='tool_result'||e.kind==='tool_call'){
  if(['read_file','list_dir','search','read_output','diff','skill'].includes(e.label))tone='read';
  if(['edit_file','write_file','delete_file'].includes(e.label))tone='write';
  if(e.label==='run')tone='run';
  if(['submit','ask_user','submit_review'].includes(e.label))tone='submit';
  if(e.tone==='error')tone='error';
 }
 else if(e.kind==='needs_input'||e.label==='needs_input'||e.label==='실패'||/fail|error/.test(e.kind)||/fail|error/.test(e.label))tone='error';
   const kindNames={read_output:'출력',diff:'비교',skill:'스킬',submit_review:'판정',read_file:'읽기',list_dir:'목록',search:'검색',edit_file:'수정',write_file:'쓰기',delete_file:'삭제',run:'명령',submit:'제출',ask_user:'질문',tool_call:'도구',note:'기록',모델:'모델','모델 전환':'전환',결과:'결과',실패:'실패',needs_input:'입력 필요',operator_answer:'답변',operator_action:'동작'};
  const shown=e.kind==='stage_start'?stageName(e.label):(kindNames[e.label]||e.label);
  return `<span class="kind-chip kind-${tone}" title="${esc(e.kind)}">${esc(shown)}</span>`;
}
// ponytail: reset time sits on the window's label row; one line per window plus the bar.
const quotaReset=(at,now)=>`<small class="quota-reset-time">${!dateAt(at)||Date.parse(at)<=now?'갱신 대기':timeTag(at,now)}</small>`;
export function quotaWindows(q,now=Date.now()) {
 if(q.kind==='api_key')return `<small>${esc(keyCredits(q))}</small>`;
 return (q.windows||[]).map(w=>`<div class="quota-window ${quotaTone(w)}"><div class="row"><span class="chip quota-label" tabindex="0" data-tip="${esc(w.label)}">${esc(w.label)}</span>${quotaReset(w.resets_at,now)}<strong>${Math.round(w.used_percent)}%</strong></div><progress max="100" value="${w.used_percent}"></progress></div>`).join('') || '<small>한도 정보 없음</small>';
}
export function accountBadge(a) {
 const text=a.state==='active'?'사용 중':a.state==='exhausted'?(a.reason?.startsWith('credit:')?'크레딧 소진':'한도 소진'):a.state==='rejected'?'거부됨':'대기';
 return `<span class="badge ${a.state==='exhausted'||a.state==='rejected'?'warning':''}">${esc(text)}${a.state==='rejected'&&a.reason?' · <span data-user>'+esc(a.reason.split('\n')[0])+'</span>':''}${a.state==='exhausted'&&a.until?' · '+timeTag(a.until)+'까지':''}</span>`;
}
export function quotaChoice(rows,choice) {
 const exact=rows.find(q=>q.key===choice);
 const accounts=rows.filter(q=>q.provider===choice);
 return exact || accounts.find(q=>q.connected && q.state==='active') || accounts[0] || rows[0];
}
export function quotaName(name,key) {
 if(key && name===key)return '';
 return String(name||'').replace(/([^\s@<>]+)@([^\s@<>]+)/g,(_,local,domain)=>Array.from(local).slice(0,Math.min(2,Array.from(local).length-1)).join('')+'***@'+domain);
}
export function quotaCredits(value) {
 if(value==null || String(value).trim()==='')return '—';
 const number=Number(value);
 return Number.isFinite(number)?Math.trunc(number).toLocaleString('en-US'):String(value);
}
export function quotaDetails(q,selected) {
 const issue=['exhausted','rejected'].includes(q.state)?accountBadge({...q,reason:quotaName(q.reason)}):'';
 return `<div class="quota-account ${q.key===selected?'selected':''}" data-quota="${esc(q.key)}" tabindex="0" role="button" aria-pressed="${q.key===selected}"><span class="quota-head"><strong class="quota-name">${q.rank}. ${esc(quotaName(q.name,q.key)||'계정 '+q.rank)}</strong>${quotaTracked(q)?`<small class="quota-observed">관측 ${timeTag(q.observed_at)}</small>`:''}</span>${issue}${!q.connected?'<small class="warning">연결 안 됨 · <a href="/settings/accounts">계정 연결 설정</a></small>':''}${q.kind==='api_key'?'':`<small class="quota-meta">${esc(quotaName(q.plan)||'플랜 —')}${q.provider==='codex'?' · credits '+esc(quotaCredits(q.credits)):''}</small>`}${quotaWindows(q)}${quotaTracked(q)&&q.error?stale(q.observed_at,quotaName(q.error)):''}</div>`;
}
let source = () => [];
export const setProviderSource = fn => { source = fn; };
export const providers = () => source();
export const providerIDs = () => providers().filter(p => p.connected).map(p => p.id);
const quotaTracked = q => q.tracked !== false;
export const quotaQueryable = q => q.connected && quotaTracked(q);
export const keyCredits = q => q.credits!=null && String(q.credits).trim()!=='' ? '잔액 '+q.credits : 'API 크레딧';
export const providerName = id => providers().find(p => p.id === id)?.name || id;
const quotaTone = w => w.used_percent>=80 || w.severity && w.severity!=='normal' ? 'warning':'';
// quotaSkipChip marks a judged window at 100% or more (§8.5): skipped, or
// kept by credits when the account allows them and credits are not known absent.
const quotaSkipChip = (q,w,credits) => w.used_percent>=100 && Date.parse(w.resets_at)>Date.now() ? (credits?.[q.key] && q.credit_state!=='none' ? '<span class="chip quota-credit">크레딧</span>' : '<span class="chip quota-skip">건너뜀</span>') : '';
// Five fixed cells per window line keep every bar on the same start and end (§18.9).
export function quotaCells(q,credits) {
 const windows=q?.connected && q.kind!=='api_key'?q.windows||[]:[];
 const balance=q?.kind==='api_key'?`<small class="quota-balance">${esc(keyCredits(q))}${quotaTracked(q)?` · 관측 ${timeTag(q.observed_at)}`:''}</small>`:'';
 const error=q && quotaTracked(q) && q.error?stale(q.observed_at,quotaName(q.error)):'';
 const lines=windows.map(w=>`<div class="quota-line ${quotaTone(w)}"><span class="chip quota-label" tabindex="0" data-tip="${esc(w.label)}">${esc(w.label)}</span><progress max="100" value="${w.used_percent}"></progress><strong>${Math.round(w.used_percent)}%</strong><small class="quota-reset">${timeTag(w.resets_at,Date.now(),resetText(w.resets_at))}</small><span class="quota-mark">${quotaSkipChip(q,w,credits)}</span></div>`).join('');
 return balance+error+lines||'<small>한도 정보 없음</small>';
}
const numericCell = (key,value,content=esc(value)) => `<td data-col="${key}" data-sort-value="${esc(value)}">${content}</td>`;
const projectProgress = d => ({total:d.goals.reduce((n,g)=>n+g.total,0),done:d.goals.reduce((n,g)=>n+g.done,0)});
export function projects(d) {
 const rows=d.projects.map(p=>{
  const {done,total}=projectProgress({goals:d.goals.filter(g=>g.project===p.id)});
  return `<tr><td data-col="project"><a data-user data-tip="${esc(p.name)}" href="/tasks?project=${esc(p.id)}">${esc(p.name)}</a></td><td data-col="path" class="mono">${clipped(p.path)}${p.error?`<small>${esc(p.error)}</small>`:''}</td>${numericCell('progress',p.error?'':total?done/total:0,p.error?'—':`${progress(total,done)} <small>${total?Math.round(done/total*100):0}%</small>`)}${numericCell('running',p.counts?.running,p.counts?.running??'—')}${numericCell('pending',p.counts?p.counts.pending+p.counts.ready:'',p.counts?p.counts.pending+p.counts.ready:'—')}<td data-col="detail"><span class="detail-actions"><span class="row-actions"><button class="small-label" data-project="${esc(p.id)}">Goal · 개요</button>${bulkExecution(p.execution_ui,false,true)}</span>${projectMenu(p)}</span></td></tr>`;
 }).join('');
 const bulk=d.projects.some(p=>p.execution_ui?.execution_control?.contract===1);
 return tableFrame({...tableDef('projects'),class:'project-table'+(bulk?' bulk-project-table':'')},'',rows,{arrow:icons.down});
}
export function projectPanel(d,tab='goals') {
 const {total,done}=projectProgress(d), p=d.project;
 const goals=d.goals.length?tableFrame('project-goals','',d.goals.map(g=>{
  const task=(d.goal_tasks||d.tasks||[]).find(t=>t.project===p.id && t.goal===g.id);
  return `<tr id="project-goal-${esc(g.id)}"><td data-col="goal"><span class="goal-line">${task?`<button class="goal-title" data-goal-open="${esc(taskKey(task))}">${clipped(goalLabel(g,true))}</button>`:`<strong>${clipped(goalLabel(g,true))}</strong>`}<small>${clipped(g.summary || g.id)}</small></span></td><td data-col="status" data-sort-value="${esc(statusName(g.status))}">${badge(g.status)}${goalIssueCard(g)}</td>${numericCell('progress',g.total?g.done/g.total:0,progress(g.total,g.done))}</tr>`;
 }).join(''),{arrow:icons.down}):empty('등록된 Goal이 없습니다.','goal-add');
 return `<h2 data-user>${esc(p.name)}</h2><div class="row detail-state">${d.engine?.state?badge(d.engine.restarting?'재시작 중':d.engine.state):''}<span class="chip">${progress(total,done)}</span></div><nav class="panel-tabs"><button data-project-tab="goals" class="${tab==='goals'?'active':''}">목표</button><button data-project-tab="overview" class="${tab==='overview'?'active':''}">개요</button></nav>`+(tab==='goals'?goals:`<dl class="overview-values"><dt>경로</dt><dd class="mono">${esc(p.path)}</dd><dt>병합 브랜치</dt><dd class="mono">${esc(p.branch||'—')}</dd><dt>설정 파일</dt><dd class="mono">${esc(p.path)}/.theora/config/theora.json</dd></dl>`);
}
export function goalIssueCard(g) {
 const link=g.issue_url, issue=g.issue ? (link && /^https:\/\//.test(link)?`<a href="${esc(link)}" target="_blank" rel="noopener noreferrer">issue #${esc(g.issue)}</a>`:`issue #${esc(g.issue)}`):'';
 const text=g.issue_close_failed || (g.issue_wait?'issue 없음 — 대기':'');
 return `<small>${issue}</small>${text?`<small class="warning">${esc(text)}</small>`:''}`;
}
export function doneTable(data,open=new Set(),order={sort:'completed',dir:'desc'},filtered=false) {
 const grouped=data.view==='goals', count=grouped?data.groups.length:data.rows.length;
 const start=count?(data.page-1)*50+1:0, end=count?start+count-1:0;
 const row=t=>`<tr data-task="${esc(taskKey(t))}" tabindex="0" role="button" aria-label="${esc(taskLabel(t)+' · '+statusName(t.status||'done'))}"><td data-col="goal">${grouped?'':goalCell(t)}</td>${taskID(t)}<td data-col="task" class="task-title">${taskCell(t)}</td><td data-col="attempt" class="mono">${t.attempt??'—'}</td><td data-col="commit" class="mono" title="${esc(t.merged_commit||'—')}">${esc((t.merged_commit||'').slice(0,12)||'—')}</td><td data-col="completed" class="muted" title="${esc(stamp(t.updated_at))}">${timeTag(t.updated_at)}</td></tr>`;
 const rows=grouped?data.groups.map(g=>{
  const key=g.project+'/'+g.goal, expanded=open.has(key);
  return `<tr class="group done-goal" data-done-goal="${esc(key)}" tabindex="0" role="button" aria-expanded="${expanded}"><td data-col="goal">${chevron(!expanded)}${goalCell(g)}</td><td data-col="id" class="mono muted"></td><td data-col="task">완료 ${g.count}개</td><td data-col="attempt" class="mono">${g.attempts}</td><td data-col="commit">—</td><td data-col="completed" title="${esc(stamp(g.completed_at))}">${timeTag(g.completed_at)}</td></tr>`+(expanded?g.rows.map(row).join(''):'');
 }).join(''):data.rows.map(row).join('');
 return `${tableFrame('done','',rows,{...order,arrow:icons.down,filterIcon:icons.filter})}${count?'':empty(filtered?'일치하는 Task가 없습니다.':'완료한 Task가 없습니다.',filtered?'filter':'')}<div class="pager"><button class="small-label" id="prev" ${data.page===1?'disabled':''}>이전</button><span>${start}–${end} / ${data.total} ${grouped?'Goal':'Task'}</span><button class="small-label" id="next" ${data.page*50>=data.total?'disabled':''}>다음</button></div>`;
}
export function usageSummary(totals) {
 const cols=[['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['cache','캐시 적중'],['output','출력'],['responses' in totals?'responses':'runs','responses' in totals?'응답 수':'run 수']];
 return cols.map(([key,label])=>key==='cache'?`캐시 적중 ${cacheHit(totals)[1]}`:`${key==='runs'?'run':key==='responses'?'응답':label} ${totals[key].toLocaleString()}`).join(' · ');
}
// Cache hits come from the two input columns the server already sends: the share of the whole
// input that was not uncached. No input means no rate.
const cacheHit = totals => {
 const input=Number(totals.input)||0, uncached=Number(totals.uncached)||0;
 return input>0?[(input-uncached)/input,((input-uncached)/input*100).toFixed(1)+'%']:['','—'];
};
export function usage(data,goals=[],by='goal') {
 const model='responses' in data.total;
 const jev=by==='goal' && 'jev' in data.total;
 const cols=[[by,by==='goal'?'Goal':by==='stage'?'역할':'모델'],['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['cache','캐시 적중'],['output','출력'],[model?'responses':'runs',model?'응답 수':'run 수'],...(model?[]:[['failed','실패']]),...(jev?[['jev','Jev (추정)']]:[])];
 const def={name:'usage',label:'사용량',class:'usage-table',dom:true,memory:'page',cols:cols.map(([key])=>key),room:by,saved:cols.slice(1).map(([key])=>key),sorts:Object.fromEntries(cols.map(([key])=>[key,'asc'])),
  columns:Object.fromEntries(cols.map(([key,label])=>[key,{label,min:key===by?160:64,width:key===by?160:64}]))};
 const max=Math.max(1,...data.rows.map(r=>r.uncached));
 const label=r=>by==='goal'?goalLabel(goals.find(g=>g.id===r.id)||{id:r.id,title:r.id},true):by==='stage'?stageName(r.id):r.id;
 const rows=data.rows.map(r=>`<tr><td data-col="${by}">${clipped(label(r),'',by!=='stage')}</td>${cols.slice(1).map(([key])=>{
  if(key==='cache'){const [value,text]=cacheHit(r);return numericCell(key,value,text);}
  const value=r[key], text=['uncached','input','output'].includes(key)?value.toLocaleString():esc(value);
  return numericCell(key,key==='jev'?String(value).replace(/^\$/,''):value,text+(key==='uncached'?`<progress value="${value}" max="${max}"></progress>`:''));
 }).join('')}</tr>`).join('');
 return data.rows.length?tableFrame(def,'',rows,{arrow:icons.down}):empty('사용량이 없습니다.');
}
// judgeUsage is the Jev (TypeSafe) table, apart from provider rows. No balance API exists.
export function judgeUsage(j) {
 if(!j)return '';
 const rows=[['today','오늘 (UTC)'],['month','이번 달 (UTC)'],['all','전체']].map(([k,label])=>`<tr><td data-col="period">${label}</td>${['requests','input','output'].map(key=>numericCell(key,j[k][key],j[k][key].toLocaleString())).join('')}${numericCell('cost',String(j[k].cost).replace(/^\$/,''),esc(j[k].cost))}</tr>`).join('');
 return `<section class="judge-usage" id="judge-usage"><h3>${esc(j.name)}</h3>${tableFrame('jev-usage','',rows,{arrow:icons.down})}<small>${j.cap?`월 상한 ${esc(j.cap)} · ${j.percent}% · `:''}${esc(j.status)} · 잔액은 <a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔</a>에서 확인</small></section>`;
}
// judgeLine is the sidebar Jev line: this month's estimate, cap, status and console link.
export function judgeLine(j) {
 if(!j)return '';
 const cap=j.cap?` / ${esc(j.cap)} · ${j.percent}%`:'';
 return `<div class="card" id="judge-line"><div class="row"><strong>Jev</strong><span class="badge ${j.status==='정상'?'':'warning'}">${esc(j.status)}</span></div><small>이번 달 ${esc(j.month.cost)} (추정)${cap}</small><a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔</a></div>`;
}
export function goalOverview(g, selected, issueURL='') {
 const done=g.tasks.filter(t=>t.status==='done').length;
 const until=g.run_control && g.execution?.contract!==1 && g.tasks.some(t=>!taskEnded(t)) && !['done','closed'].includes(g.status)?actionButton('이 Goal까지 실행','run-until',`data-target="${esc(g.id)}"`):'';
 const issue=g.issue?(/^https?:\/\//.test(issueURL)?`<a href="${esc(issueURL)}" target="_blank" rel="noopener noreferrer">issue #${esc(g.issue)}</a>`:`issue #${esc(g.issue)}`):'';
 return `<h2 data-user>${esc(goalLabel(g,true))}</h2><div data-user class="markdown">${md(g.summary)}</div><div class="row">${badge(g.status)} ${issue} <span class="chip">${progress(g.tasks.length,done)}</span>${until}${!['done','closed'].includes(g.status)?bulkExecution(g.execution_ui):''}</div><ul class="goal-checklist">${g.tasks.map(t=>`<li data-task="${esc(taskKey({...t,goal:g.id,project:g.project}))}" class="${selected===taskKey({...t,goal:g.id,project:g.project})?'selected':''}"><button data-user data-task="${esc(taskKey({...t,goal:g.id,project:g.project}))}"><span class="mono">${t.status==='done'?'[x]':'[ ]'}</span> ${esc(taskLabel(t))}</button>${badge(taskStatus(t))}</li>`).join('')}</ul><section data-user class="markdown">${md(g.design || g.spec)}</section>`;
}
export function taskOverview(t, goal) {
 return `<div id="overview-data">${taskOverviewData(t,goal)}</div>`;
}
export function taskOverviewData(t, goal={}) {
 const links=ids=>ids.map(id=>{const [goal,taskID]=id.includes('/')?id.split('/'):[t.goal,id];const task=(t.related||[]).find(r=>r.goal===goal && r.id===taskID);return task?taskLink(task)+badge(taskStatus(task)):esc(id);}).join(' ')||'없음';
 const brief=t.brief || {why:goal.summary || goal.title || t.goal_title,what:t.title,how:'spec 원문 참고'}, run=t.runs.at(-1);
 const who=roleName('implementer')+'가 구현하고 '+roleName('reviewer')+'가 검토합니다'+(run?` · ${stageName(run.stage)} · ${processText(run.attempt,run.round)} · ${statusName(run.status)}`:' · run 없음');
 const when=`선행 ${links(t.before)} 다음 · 후행 ${links(t.after)} 전 · ${badge(taskStatus(t))} · ${processText(t.attempt,t.round)}`;
 const where=`<code>theora/${esc(t.goal+'/'+t.id)}/a${esc(t.attempt)}</code> <code>goal/${esc(t.goal)}</code><br>touches: ${esc((t.touches||[]).join(', '))}<br>merged_commit: <code>${esc(t.merged_commit)||'—'}</code>`;
 const rows=[['왜',mdInline(esc(brief.why))],['무엇을',mdInline(esc(brief.what))],['어떻게',mdInline(esc(brief.how))],['누가',esc(who)],['언제',when],['어디서',where]];
 const range=t.execution?`<section class="execution-range"><h3>시작 범위</h3><p>이 Task와 필요한 미완료 선행 Task 전체를 시작합니다. 종료는 이 Task만 대상으로 합니다.</p>${(t.execution_before||[]).map(dep=>taskLink({...dep,project:t.project})+badge(taskStatus(dep))).join(' ')||'미완료 선행 없음'}</section>`:'';
 const overview=rows.map(([label,text])=>`<tr><th scope="row" data-col="item">${label}</th><td data-col="content" ${['왜','무엇을','어떻게','어디서'].includes(label)?'data-user ':''}class="markdown">${text}</td></tr>`).join('');
 const runs=t.runs.map(r=>`<tr>${numericCell('id',r.id)}${numericCell('attempt',r.attempt)}${numericCell('round',r.round)}<td data-col="stage">${esc(stageName(r.stage))}</td><td data-col="status">${esc(statusName(r.status))}</td><td data-col="failure"><span data-user>${esc(r.failure)}</span></td>${numericCell('started',dateAt(r.started_at)?.getTime()??'',timeTag(r.started_at))}${numericCell('finished',dateAt(r.finished_at)?.getTime()??'',timeTag(r.finished_at))}${numericCell('uncached',r.uncached)}${numericCell('output',r.output)}</tr>`).join('');
 return range+tableFrame('overview','',overview,{arrow:icons.down})+`<details><summary>완료 조건 · 변경 허용 경로 · spec 원문</summary><div data-user class="markdown">${md(t.spec)}</div></details><div class="run-table">${tableFrame('runs','',runs,{arrow:icons.down})}</div>`;
}
export function roleEntryBadge(accounts,provider,now=Date.now()) {
 const rows=accounts.filter(a=>a.provider===provider && a.connected);
 if(!rows.length)return '';
 if(rows.every(a=>a.state==='rejected'))return '<span class="badge warning">거부됨</span>';
 if(rows.every(a=>a.state==='exhausted' && Date.parse(a.until)>now)) {
  const until=rows.reduce((first,a)=>Date.parse(a.until)<Date.parse(first)?a.until:first,rows[0].until);
  return `<span class="badge warning">한도 소진 · ${timeTag(until,now)}까지</span>`;
 }
 return '';
}
// Optional roles: an empty list turns them off (DESIGN 17.35-4).
export const offRoles=['curator','retro'];
export function configuredModels(roles) {
 return new Set(Object.values(roles).flat().map(r=>r.provider+':'+r.model));
}
export function modelMenu(name,value,models,shown=[],configured=new Set(),index=0,count=1) {
 // Every option keeps the 16 check cell at the front so labels start in one column (UI 표준 §5.10).
 const option=(key,label)=>`<button type="button" role="option" class="menu-item" data-pick="${esc(key)}" aria-selected="${value===key}" title="${label}"><span class="menu-check" aria-hidden="true">${value===key?icons.check:''}</span><span class="menu-label">${label}</span></button>`;
 const groups=providerIDs().map(provider=>{
  const items=new Map((models[provider]||[]).map(m=>[m.id,m]));
  for(const key of [...configured,value])if(key.startsWith(provider+':') && !items.has(key.slice(provider.length+1)))items.set(key.slice(provider.length+1),{id:key.slice(provider.length+1),listed:false,context_tokens:0});
  const list=[...items.values()].sort((a,b)=>a.id.localeCompare(b.id)).filter(m=>!shown.length || shown.includes(provider+':'+m.id) || configured.has(provider+':'+m.id) || value===provider+':'+m.id);
  return list.length?`<div role="group" aria-label="${providerName(provider)}"><div class="menu-head">${providerName(provider)}</div>${list.map(m=>option(provider+':'+m.id,esc(m.id)+(m.listed?'':' (목록에 없음)'))).join('')}</div>`:'';
 }).join('');
 const move=(label,step,off)=>`<button type="button" role="option" class="menu-item" data-move="${step}" ${off?'disabled':''}>${label}</button>`;
 return (offRoles.includes(name)?option('','끄기'):'')+groups+`<div class="menu-actions" role="group" aria-label="순서">${move('위로','up',index===0)}${move('아래로','down',index===count-1)}${count>1?'<button type="button" role="option" class="menu-item menu-danger" data-move="delete">삭제</button>':''}</div>`;
}
// The roles whose saved array names this model, in role order: the row's `쓰는 역할` cell, and the
// reason a picked model cannot be unpicked (§18.9).
const roleOrder=['implementer','reviewer','maestro','briefer','curator','retro'];
export function modelUsers(roles,key) {
 return roleOrder.map(name=>[name,(roles[name]||[]).filter(r=>r.provider && r.provider+':'+r.model===key).length]).filter(([,count])=>count).map(([name,count])=>roleName(name)+' '+count).join(' · ');
}
// A model's abilities come from this lookup first, then a typed value, then the saved one (§18.9).
// given says whether this lookup answered, so a failed or window-less provider leaves the parts to a person.
function modelAbilities(provider,m,status,saved,windowEdits,effortEdits) {
 const key=provider+':'+m.id, stored=(saved[provider]||[]).find(s=>s.id===m.id)||{};
 const given=!m.capability_lookup_failed && status?.ok!==false;
 const providerWindow=given?Number(m.provider_tokens||0):0;
 const providerEfforts=given && Array.isArray(m.reasoning_efforts)?m.reasoning_efforts:null;
 const typed=windowEdits[key], typedEfforts=effortEdits[key];
 const window=providerWindow>0?providerWindow:typed!==undefined?typed:Number(stored.context_tokens||0);
 const efforts=providerEfforts??typedEfforts??(Array.isArray(stored.reasoning_efforts)?stored.reasoning_efforts:null);
 return {key,stored,given,providerWindow,providerEfforts,window,efforts,tier:given?m.service_tiers:(stored.service_tiers??m.service_tiers)};
}
const thousands=value=>Number(value).toLocaleString();
// A part this lookup did not give becomes a button inside its own cell that opens the model's edit panel (§18.9).
const editable=(cell,key,part,text,note)=>`<td ${cell}>${text}${note}<button type="button" class="cell-edit" data-model-edit="${esc(key)}" data-edit-part="${part}" aria-haspopup="dialog" aria-label="${part==='window'?'창 지정':'지원 강도 지정'}">${icons.pencil}</button></td>`;
function modelWindowCell(a,canEdit) {
 const text=a.window>0?thousands(a.window):'—', note=a.providerWindow>0||a.window<=0?'':'<small>설정값</small>';
 const cell=`data-col="window" data-sort-value="${a.window>0?String(a.window):''}"`;
 return canEdit?editable(cell,a.key,'window',text,note):`<td ${cell}>${text}${note}</td>`;
}
function modelEffortsCell(a,canEdit) {
 const list=a.efforts, text=!Array.isArray(list)?'미확인':!list.length?'미지원':list.join(' · ');
 const note=a.providerEfforts || !Array.isArray(list)?'':'<small>설정값</small>';
 const cell=`data-col="efforts" data-sort-value="${esc(text)}"`;
 return canEdit?editable(cell,a.key,'efforts',text,note):`<td ${cell}>${text}${note}</td>`;
}
function modelRow(a,m,state) {
 const users=modelUsers(state.roles,a.key), fast=fastTier({service_tiers:a.tier});
 return `<tr data-model="${esc(m.id)}" data-key="${esc(a.key)}" data-used="${state.checked}"><td data-col="shown"><label class="model-check" title="${state.used?'역할에 설정됨':''}"><input type="checkbox" data-shown="${esc(a.key)}" ${state.checked?'checked':''} ${state.used?'disabled':''}><span class="menu-check" aria-hidden="true"></span></label></td><td data-col="model"><strong title="${esc(m.id)}">${esc(m.id)}</strong>${state.isNew?'<span class="badge">새 모델</span>':''}${state.used?'<small>사용 중</small>':''}</td>${modelWindowCell(a,state.checked&&a.providerWindow===0)}${modelEffortsCell(a,state.checked&&!a.providerEfforts)}<td data-col="fast">${fast?icons.zap:''}</td><td data-col="roles" data-sort-value="${esc(users)}">${esc(users)||'—'}</td></tr>`;
}
// 사용 모델 표: provider마다 tbody 하나와 그 첫 행의 그룹 머리, 모델마다 한 행 (§18.9).
// A group head carries the provider name, the pick count and the list note left of it.
export function shownModelsCard(models,shown,roles,windowEdits={},effortEdits={},saved={},newModels=new Set(),busy=false,view={}) {
 const usedOnly=view.usedOnly!==false, filtered=String(view.search||'');
 const groups=providerIDs().map(provider=>{
  const items=models[provider]||[], status=models.status?.[provider];
  const note=!status?'목록 받는 중…':!status.ok?'목록을 받지 못함 · 설정값만':!items.length?'이 provider의 모델 없음':'';
  let picked=0;
  const rows=items.map(m=>{
   const ability=modelAbilities(provider,m,status,saved,windowEdits,effortEdits);
   const used=!!modelUsers(roles,ability.key), checked=shown.includes(ability.key)||used;
   if(checked)picked++;
   return modelRow(ability,m,{roles,used,checked,isNew:newModels.has(ability.key)});
  }).join('');
  return `<tbody data-provider="${provider}"><tr class="provider-group group"><td colspan="6"><div class="group-head"><i class="dot provider-${provider}"></i><strong>${providerName(provider)}</strong><small class="menu-note" title="${esc(status?.error||'')}">${note}</small><span class="count">${picked} / ${items.length}</span></div></td></tr>${rows}</tbody>`;
 }).join('');
 const table=tableFrame('models','','',{arrow:icons.down}).replace('<tbody></tbody>',groups);
 return `<section class="settings-section models-card" id="models-card"><div class="row"><h2>사용 모델</h2><small class="save-status" data-save="models" role="status"></small></div><p>역할에서 선택할 모델을 고릅니다. 이미 사용 중인 모델은 목록에 남습니다. provider가 주지 않은 창·강도는 칸을 눌러 적거나 잽니다.</p><div class="row models-tools"><input type="search" class="models-search" data-models-search aria-label="모델 찾기" placeholder="모델 찾기" value="${esc(filtered)}"><button type="button" class="small-label" data-models-used aria-pressed="${usedOnly}">쓰는 모델만</button>${actionButton(busy?'갱신 중…':'새 모델 갱신','models-refresh',busy?'disabled':'')}</div>${table}<p class="menu-empty" data-models-empty hidden>일치하는 모델 없음</p><p class="model-error"></p></section>`;
}
// The edit panel holds only the parts this provider did not give (§18.9).
export function modelEditPanel(edit) {
 const disabled=edit.busy?' disabled':'', window=edit.windowPart?`<label class="model-edit-field">창<input type="number" min="0" step="1" data-window="${esc(edit.key)}" aria-label="${esc(edit.model)} 컨텍스트 창 (토큰)" value="${edit.windowValue>0?edit.windowValue:''}" placeholder="${edit.placeholder>0?edit.placeholder:''}"${disabled}></label>`:'';
 const efforts=edit.effortPart?`<fieldset class="model-efforts"><legend>지원 강도</legend>${effortOrder.map(level=>`<label><input type="checkbox" data-effort="${esc(edit.key)}" data-level="${level}" ${edit.effortList.includes(level)?'checked':''}${disabled}><span>${level}</span></label>`).join('')}</fieldset>`:'';
 const errors=edit.errors.map(text=>`<p class="model-error">${esc('측정 실패 ('+text+')')}</p>`).join('');
 // Each part has its own 측정, so a known window is not measured again with the strengths.
 const measure=(part,label)=>`<button type="button" class="small-label" data-action="models-measure" data-part="${part}"${disabled}${edit.busy===part?' aria-busy="true"':''}>${edit.busy===part?'측정 중…':label}</button>`;
 return `<p class="model-edit-title"><strong>${esc(edit.model)}</strong> <small>${esc(edit.provider)}</small></p>${window}${efforts}${errors}<div class="row">${edit.windowPart?measure('window','창 측정'):''}${edit.effortPart?measure('efforts','강도 측정'):''}<button type="button" class="small-label" data-action="models-clear"${disabled}>지우기</button></div>`;
}
export const effortOrder=['none','low','medium','high','xhigh','max'];
export const modelLevels=c=>effortOrder.filter(e=>c.reasoning_efforts?.includes(e));
export function effortTrack(range) {
 range.style.setProperty('--gaps',String(Math.max(1,Number(range.max))));
 range.style.setProperty('--at',String(Math.max(0,Number(range.value))));
}
export const fastTier=c=>c.service_tiers?.find(t=>t.id==='priority'||t.name?.toLowerCase()==='fast');
export const effortNote=(c,value)=>!Array.isArray(c.reasoning_efforts)?'지원 미확인':!modelLevels(c).length?'강도 미지원':!modelLevels(c).includes(value)?'지원 목록에 없음':'';
// A role row reads the model's stored abilities for its window, its strength list comes from the saved
// capabilities of `/api/settings` (§18.9), and only a list with a real choice keeps the steps (§5.9).
export const roleTableOrder=['implementer','reviewer','maestro','briefer','curator','retro'];
const roleNotes={implementer:'Task worktree에서 구현',reviewer:'독립 diff 검토',maestro:'Goal 조정',briefer:'Telegram 브리핑',curator:'교훈 갱신 · 모델의 끄기를 선택하면 끄기',retro:'운영 회고 · 모델의 끄기를 선택하면 끄기'};
const tagText=html=>String(html).replace(/<[^>]*>/g,'').trim();
function roleAbility(key,view={}) {
 const colon=key.indexOf(':'), provider=colon<0?'':key.slice(0,colon), id=key.slice(colon+1);
 const live=(view.models?.[provider]||[]).find(m=>m.id===id);
 return modelAbilities(provider,live||{id},view.models?.status?.[provider],view.saved||{},view.windowEdits||{},{});
}
export const roleWindowText=a=>a.window>0?thousands(a.window):'—';
// One strength cell: the steps while there is a choice, else the value alone with its note (§5.9, §18.9).
export function roleEffortInner(current,capability) {
 const c=capability||{}, levels=modelLevels(c), text=[current,effortNote(c,current)].filter(Boolean).join(' · ');
 if(!levels.length || (levels.length===1 && levels[0]===current))return `<span class="effort-text">${esc(text)}</span>`;
 return `<label class="effort-control"><input name="effort" aria-label="강도" type="range" min="0" max="${levels.length-1}" step="1" value="${Math.max(0,levels.indexOf(current))}" data-current="${esc(current)}"><output>${esc(text)}</output></label>`;
}
export function roleRow(name,r,index,count,view={},hidden=false) {
 const models=view.models||{}, value=r.provider?r.provider+':'+r.model:'', fast=fastTier(models[r.provider]?.find(m=>m.id===r.model)||{});
 const ability=roleAbility(value,view), current=r.effort||'', badge=roleEntryBadge(view.accounts||[],r.provider);
 // A model without a Fast tier keeps its cell slot, so names start in one column (§5.2).
 const fastAttrs=fast?'':` disabled aria-hidden="true" tabindex="-1"`;
 const capability=(view.saved?.[r.provider]||[]).find(m=>m.id===r.model)||{};
 return `<tr data-role-row="${index}" data-model="${esc(value)}" data-tier="${esc(r.service_tier||'')}" data-effort="${esc(current)}" tabindex="0" aria-roledescription="드래그로 순서 변경 · Alt+위/아래"${hidden?' hidden':''}><td data-col="order" data-sort-value="${index+1}">${index+1}</td><td data-col="model"><div class="model-pick"><button type="button" class="model-name" aria-haspopup="listbox" aria-expanded="false"><strong>${esc(r.model)||'모델 선택'}</strong></button><div class="model-menu role-menu" role="listbox" aria-label="모델" popover="manual" hidden>${modelMenu(name,value,models,view.shown||[],configuredModels(view.roles||{}),index,count)}</div></div><p class="model-error"></p></td><td data-col="provider">${esc(r.provider)}</td><td data-col="window" data-sort-value="${ability.window>0?ability.window:''}">${roleWindowText(ability)}</td><td data-col="efforts" data-sort-value="${esc(current)}">${roleEffortInner(current,capability)}</td><td data-col="fast" data-sort-value="${fast?'1':''}"><button type="button" class="icon-btn fast-toggle" aria-pressed="${!!fast&&r.service_tier===fast.id}" aria-label="빠른 모드" data-tier="${esc(fast?.id||'')}"${fastAttrs}>${icons.zap}</button></td><td data-col="state" data-sort-value="${esc(tagText(badge))}"><span class="entry-state">${badge}</span></td></tr>`;
}
// The role's head row: fold chevron, name, its note, the inheritance note, an off chip, the model count,
// the save mark and the add button right (§18.9).
function roleHead(name,{list,off,collapsed,view}) {
 // A role with its own array no longer follows a parent, so the note goes with that edit (§18.9).
 const parent=view.edited?.has?.(name)?'':(view.inherited||{})[name], count=list.length;
 return `<tr class="role-group group"><td colspan="7"><div class="group-head"><button type="button" class="icon-btn role-fold" data-role-fold="${esc(name)}" aria-expanded="${!collapsed}" aria-label="${esc(roleName(name))} ${collapsed?'펼치기':'접기'}">${chevron(collapsed)}</button><strong>${roleName(name)}</strong><small class="role-note" title="${esc(roleNotes[name])}">${esc(roleNotes[name])}</small><small class="role-inherited">${parent?esc(roleName(parent))+' 설정을 따름':''}</small>${off?'<span class="chip">꺼짐</span>':''}<span class="count">${count}</span><small class="save-status" data-save="role:${esc(name)}" role="status"></small>${actionButton('모델 추가','role-add',`data-role-add="${esc(name)}"`)}</div></td></tr>`;
}
// The head followed by the saved array's rows in its own order; an empty optional role still shows one
// row so its model can be chosen again. The order on screen is presentation only (§18.4, §18.9).
export function roleRows(name,view={}) {
 const list=(view.roles||{})[name]||[], off=offRoles.includes(name)&&!list.length, collapsed=!!view.collapsed?.has?.(name);
 const shown=list.length?list:[{provider:'',model:'',effort:'high'}];
 return roleHead(name,{list,off,collapsed,view})+shown.map((r,i)=>roleRow(name,r,i,Math.max(1,list.length),view,collapsed)).join('');
}
// Roles table: one tbody per role, its first row the group head, then the role's rows (§18.9).
export function roleGroup(name,view={}) {
 const list=(view.roles||{})[name]||[];
 return `<tbody data-role="${esc(name)}" data-off="${offRoles.includes(name)&&!list.length}" data-edited="${!!view.edited?.has?.(name)}">${roleRows(name,view)}</tbody>`;
}
export function roleCards(view={}) {
 return tableFrame('roles','','',{arrow:icons.down}).replace('<tbody></tbody>',roleTableOrder.map(name=>roleGroup(name,view)).join(''));
}
export function telegramState(t) {
 return `<p>연결된 chat: ${esc(t.chat_title||'없음')}</p><p>연결 대기: ${esc(t.pending?.chat_title||'없음')}</p>${actionButton('이 chat 연결','telegram-bind',t.pending?'':'disabled')}${actionButton('테스트 메시지','telegram-test',t.chat_title?'':'disabled')}${actionButton('연결 해제','telegram-unbind',t.configured?'':'disabled')}<p class="warning">${esc(t.error)}</p>`;
}
export function accountRow(a,credits={}) {
 const attrs=`data-provider="${esc(a.provider)}" data-account="${esc(a.key)}"`;
 const tokenAt=String(a.expires_at??'');
 const tokenPast=tokenAt && !tokenAt.startsWith('0001') && Date.parse(tokenAt)<Date.now();
 const tokenText=a.kind==='api_key'?'':tokenPast?`토큰 만료됨 · 다음 사용 때 갱신 (${stamp(a.expires_at)})`:`토큰 만료 ${stamp(a.expires_at)}`;
 return `<tr ${attrs} tabindex="0" aria-roledescription="드래그로 순서 변경 · Alt+위/아래"><td data-col="account" data-sort-value="${esc(a.rank+'. '+(a.name||'계정 '+a.rank))}" title="${esc([a.account_id,tokenText].filter(Boolean).join(' · '))}"><strong data-user>${a.rank}. ${esc(a.name||'계정 '+a.rank)}</strong>${accountBadge(a)}${a.kind==='api_key'?'<span class="chip">API 키</span>':''}${!a.connected?'<small>연결 안 됨</small>':''}<p class="error-text">${esc(a.error)}</p></td><td data-col="usage" class="quota-use"></td><td data-col="detail" class="account-detail">${accountDetail(a)}</td><td data-col="accountActions" class="account-actions">${a.kind==='api_key'?'':`<button type="button" class="small-label credit-toggle" data-credits="${esc(a.key)}" aria-pressed="${!!credits[a.key]}">한도 뒤 크레딧</button><small class="save-status" data-save="credits:${esc(a.key)}" role="status"></small><p class="model-error"></p>`}${actionButton(a.kind==='api_key'?'키 삭제':'연결 해제','provider-disconnect',attrs+' data-name="'+esc(a.name||'계정 '+a.rank)+'" data-kind="'+esc(a.kind)+'" class="btn-danger"')}</td></tr>`;
}
export function accountDetail(a) {
 const expired=Date.parse(a.subscription_until)<=Date.now();
 const credit=a.kind==='api_key'?'':a.credits!=null && String(a.credits).trim()!==''?`크레딧 ${a.credits}`:a.credit_state==='usable'?'크레딧 있음':'';
 return (a.plan?`<p>플랜 ${esc(a.plan)}</p>`:'')+(a.subscription_until?`<p class="${expired?'warning':''}">구독 만료 ${timeTag(a.subscription_until)}</p>`:'')+(credit?`<p>${esc(credit)}</p>`:'');
}
export function accountDialog() {
 const choices=providers().map(p=>(p.login?actionButton(p.name+' 로그인','provider-connect',`data-provider="${p.id}"`):'')+(p.key?actionButton(p.name+' API 키','provider-key-open',`data-provider="${p.id}"`):'')).join('');
 return `<h2>계정 추가</h2><p class="dialog-note">공급자에 로그인하거나 API 키를 저장합니다.</p><div class="dialog-body"><div id="account-choices">${choices}</div><div id="claude-key-form" hidden><label>API 키<input id="claude-key-input" type="password" autocomplete="off"></label><div id="key-workspace"><label>워크스페이스 ID (선택)<input id="claude-workspace-input" type="text" autocomplete="off" placeholder="wrkspc_…"></label><p>조직 범위 키는 Claude Console의 Workspaces에서 ID를 복사하세요. 특정 워크스페이스에 속한 키는 비워 둡니다.</p></div></div></div><div class="dialog-actions"><button type="button" data-action="account-cancel">취소</button><button type="button" class="btn-accent" data-action="provider-key" hidden>저장</button></div>`;
}
export function accountGroups(data) {
 const groups=providers().map(p=>p.id).map(provider=>{
  const accounts=data.accounts.filter(a=>a.provider===provider);
  const error=data.login_error?.provider===provider?data.login_error:null;
  if(!accounts.length && !error)return '';
  // The provider band wears the board's group row shape: dot, name, count in the cell (UI 표준 §5.2).
  return `<tbody data-provider="${provider}"><tr class="provider-group group"><td colspan="4"><i class="dot provider-${provider}"></i><strong>${providerName(provider)}</strong><span class="count">${accounts.length}</span></td></tr>${error?`<tr class="provider-error"><td colspan="4" class="error-text" role="alert">${esc(error.message)} · ${timeTag(error.at)}</td></tr>`:''}${accounts.map(a=>accountRow(a,data.credits)).join('')}</tbody>`;
 }).join('');
 return '<div class="row account-tools">'+actionButton('계정 정보 새로고침','accounts-refresh')+actionButton('계정 추가','account-add','class="btn-accent"')+'</div>'+tableFrame('accounts','','',{arrow:icons.down}).replace('<tbody></tbody>',groups);
}
// judgeKeyCard stores the Jev key like the Telegram bot token (§13.2) and holds
// the on/off toggle and key delete (§12.9); only key presence is shown.
export function judgeKeyCard(j) {
 return `<div class="settings-section" id="judge-key"><div class="row"><h2>Jev (TypeSafe)</h2><button type="button" class="icon-btn" aria-label="Jev 사용" data-tip="Jev 사용" data-judge-enabled aria-pressed="${!!j?.enabled}">${icons.power}</button><small class="save-status" data-save="judge" role="status"></small></div><p class="model-error"></p><p>판정 모델 API 키를 확인한 뒤 저장합니다. 켜기·끄기와 키 저장·삭제는 실행 중인 엔진에 바로 적용되며, 꺼져 있거나 키가 없으면 Jev 없이 진행합니다.</p><label>API 키<input id="judge-key-input" type="password" autocomplete="off" placeholder="API key"></label><div class="key-actions"><button type="button" data-action="key-cancel" data-input="judge-key-input">취소</button><button type="button" data-action="judge-key">저장</button></div>${actionButton('키 삭제','judge-delete',j?.key?'':'disabled')}<p>키 ${j?.key?'있음':'없음'} · <a href="${esc(j?.url||'')}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔</a></p></div>`;
}
export function budgetCard(budget) {
 if (!budget || budget.error) return `<div class="settings-section budget-card"><h2>코드 예산</h2><p class="error-text">${esc(budget?.error||'예산 정보를 읽지 못했습니다.')}</p></div>`;
 const items=[['core_lines','core 합계 줄'],['core_package_lines','최대 core 패키지 줄'],['cmd_theora_lines','cmd/theora 줄'],['core_packages','core 패키지 수'],['sqlite_tables','SQLite 테이블 수']];
 const rows=items.map(([key,title])=>{const limit=budget.limits[key], measured=budget.measured[key], rate=100*measured/limit;return `<tr class="${rate>=90?'warning':''}"><td data-col="item">${title}</td>${numericCell('limit',limit)}${numericCell('measured',measured)}${numericCell('rate',rate,rate.toFixed(1)+'%')}</tr>`;}).join('');
 return `<div class="settings-section budget-card"><h2>코드 예산</h2><p class="mono">${esc(budget.root)}</p>${tableFrame('budget','',rows,{arrow:icons.down})}<small>보기 전용 · 상한은 저장소의 theora.budget.json에서 Goal을 거쳐 바뀝니다.</small></div>`;
}
export function retroStatus(retro) {
 if(!retro)return '';
 const last=retro.last;
 return `<p>${retro.configured?'역할 설정됨':'역할 미설정'} · 다음 실행 예정: ${retro.next?timeTag(retro.next):'없음'}</p>${last?`<p>지난 run ${esc(last.id)} · ${timeTag(last.finished_at)} · ${esc(last.trigger)} · ${esc(statusName(last.status))} · 카드 ${esc(last.cards)}개${last.failure?' · '+esc(last.failure):''}</p>`:'<p>지난 실행 없음</p>'}${retro.running?'<p>실행 중</p>':''}`;
}
export function retroCard(retro) {
 if(!retro)return '';
 return `<div class="settings-section" id="retro-card"><h2>자가개선</h2><p>빈도와 시각은 다음 tick부터 적용됩니다. 역할 미설정이면 빈도는 저장만 됩니다.</p><label>빈도<select data-retro="every">${['off','12h','1d','3d','7d'].map(value=>`<option value="${value}" ${retro.every===value?'selected':''}>${value}</option>`).join('')}</select></label><label>시각<input type="time" data-retro="at" value="${esc(retro.at)}" required></label><small class="save-status" data-save="retro" role="status"></small><p class="model-error" role="alert"></p><div id="retro-status">${retroStatus(retro)}</div>${actionButton('지금 한 번 실행','retro-run')}</div>`;
}
const compareNumber = (value,digits=1) => value==null?'–':Number(value).toFixed(digits);
const compareArms = arms => arms.map(a=>`<span data-user class="chip compare-arm-chip">${esc(a.name)} ${esc(a.provider)}/${esc(a.model)}</span>`).join(' ');
const compareProgress = tasks => `${progress(tasks.total,tasks.done)} ${tasks.running?badge('running')+' '+esc(tasks.running):''}`;
export function compareList(data) {
 const rows=data.compares||[];
 return rows.length?`<div class="run-table">${tableFrame('compare-list','',rows.map(c=>`<tr data-compare="${esc(c.id)}" tabindex="0"><td data-col="compare"><strong data-user>${esc(c.id)}</strong><br><small>${timeTag(c.created_at)}</small></td><td data-col="arms">${compareArms(c.arms)}</td>${numericCell('pairs',c.pairs)}${numericCell('progress',c.tasks.total?c.tasks.done/c.tasks.total:0,compareProgress(c.tasks))}<td data-col="result">${c.summary.map(s=>`<span data-user>${esc(s.arm)}</span> ${s.passed}/${s.n}`).join(' · ')}</td></tr>`).join(''),{arrow:icons.down})}</div>`:empty('비교가 없습니다.','compare-new');
}
export function compareReport(data,goalPending=null) {
 const pending=goalPending?.goal===data.goal?goalPending.action:'', start=pending?pending==='goal-start':data.stopped;
 const control=actionButton(pending?(start?'시작 중…':'일시정지 중…'):(start?'시작':'일시정지'),'goal-'+(start?'start':'stop'),`data-goal="${esc(data.goal)}" ${pending?'disabled aria-busy="true"':''}`);
 const head=`<div class="detail-context">비교 · ${esc(goalLabel({seq:data.goal_seq,id:data.goal}))}</div><h2 data-user>${esc(data.id)}</h2><div class="row detail-state">${compareArms(data.arms)}<span class="chip">쌍 ${data.pairs_total}</span>${compareProgress(data.tasks)}<small>${timeTag(data.created_at)}</small><a class="btn" href="/api/compare/report/${esc(data.id)}" target="_blank" rel="noopener noreferrer">JSON</a>${control}</div>`;
 const summary=data.summary.map(s=>`<tr><td data-col="arm" data-user>${esc(s.arm)}</td>${numericCell('n',s.n)}${numericCell('passed',s.passed)}${numericCell('r1',s.r1_pass_rate,esc(s.n?`${s.r1_passed}/${s.n} (${compareNumber(s.r1_pass_rate*100)}%)`:'–'))}${numericCell('rounds',s.rounds_mean,compareNumber(s.rounds_mean))}${numericCell('uncached',s.implement_uncached)}${numericCell('output',s.implement_output)}${numericCell('wall',s.wall_mean_min,s.wall_mean_min==null?'–':compareNumber(s.wall_mean_min)+'m')}${numericCell('findings',s.findings)}</tr>`).join('');
 const columns=[['pair','쌍'],['task','Task'],...data.arms.map(a=>['arm-'+a.name,esc(a.name)])];
 const def={name:'compare-pairs',label:'비교 쌍 결과',class:'detail-table',dom:true,memory:'page',cols:columns.map(([key])=>key),room:'task',saved:columns.filter(([key])=>key!=='task').map(([key])=>key),sorts:Object.fromEntries(columns.map(([key])=>[key,'asc'])),
  columns:Object.fromEntries(columns.map(([key,label])=>[key,{label,min:key==='task'?160:key==='pair'?64:96,width:key==='task'?160:key==='pair'?64:96}]))};
 const pairs=data.pairs.map(p=>{
  const label=p.source_seq?`${goalLabel({seq:p.source_seq.goal})}/${taskLabel({seq:p.source_seq.task,title:p.source_title})}`:p.source;
  return `<tr data-compare="${esc(data.id)}">${numericCell('pair',p.pair)}<td data-col="task"><button data-task="${esc(p.source)}" title="${esc(label)}"><span data-user data-tip="${esc(label)}">${esc(label)}</span></button></td>${data.arms.map(a=>`<td data-col="arm-${esc(a.name)}">${compareCell(data.goal,p.arms[a.name])}</td>`).join('')}</tr>`;
 }).join('');
 const rule=data.rule?data.arms.slice(1).map(a=>`${esc(a.name)}/${esc(data.arms[0].name)}: PASS율 차 ${compareNumber(data.rule.pass_gap_points[a.name])}p · implement 토큰 비율 ${compareNumber(data.rule.implement_token_ratio[a.name],3)}`).join(' · '):'아직 끝난 attempt가 없는 arm이 있습니다';
 return `<section>${head}<h3>arm 요약</h3><div class="run-table">${tableFrame('compare-summary','',summary,{arrow:icons.down})}</div><h3>쌍 결과</h3><div class="run-table">${tableFrame(def,'',pairs,{arrow:icons.down})}</div><p class="muted">사전 등록 룰(DESIGN §18.8): 20쌍 이상 · r1 PASS율 차 15%p 이내 · 비용 절반 이하. 현재 쌍 ${data.pairs_total} · ${rule}</p></section>`;
}
function compareCell(goal,c) {
 if(!c)return '–';
 const result=c.finished?`${badge(c.outcome)} · ${processText(c.attempt,c.rounds)} · ${compareNumber(c.implement_uncached/1000)}k/${compareNumber(c.implement_output/1000)}k · ${compareNumber(c.wall_min)}m`:badge(c.status);
 const execution=(c.finished?'':` · ${processText(c.attempt,c.rounds)}`)+(c.attempt>1||c.execution>1||!c.finished?` · 실행 ${c.execution}`:'');
 return `<button data-task="${esc(goal+'/'+c.task)}">${result}${execution}${c.questions>0?' · 질문 '+c.questions:''}</button>`;
}
export function compareDialog(id) {
 return `<form id="compare-form" class="dialog-form"><h2>비교 만들기</h2><p class="dialog-note">arm과 완료 Task를 고른 뒤 등록합니다.</p><div class="dialog-body"><fieldset><label>id <input name="id" value="${esc(id)}" pattern="[a-z0-9-]{1,24}" maxlength="24" required></label><h3>arm</h3><div id="compare-arms"></div><button type="button" class="small-label" data-action="compare-arm-add">arm 추가</button><h3>Task 선택 · <output id="compare-count">선택 0개</output></h3><input id="compare-search" aria-label="완료 Task 검색" placeholder="id · 제목 · spec 검색"><div id="compare-candidates"></div><button type="button" class="small-label" id="compare-more" data-action="compare-more" hidden>더 보기</button><p id="compare-error" class="error-text" role="alert"></p></fieldset></div><div class="dialog-actions"><button type="button" data-action="compare-cancel">취소</button><button type="submit" class="btn-accent">등록</button></div></form>`;
}
export function compareArm(name,models={}) {
 return `<section class="card compare-arm" data-model=""><div class="row"><label>이름 <input name="arm" value="${esc(name)}" pattern="[a-z0-9]{1,12}" maxlength="12" required></label><div class="model-pick"><button type="button" class="model-name" aria-haspopup="listbox" aria-expanded="false">모델 선택</button><div class="model-menu" role="listbox" aria-label="모델" hidden>${modelMenu('compare','',models)}</div></div><label>effort <select name="effort"><option value="high" selected>high · 지원 미확인</option></select></label><button type="button" class="fast-toggle" aria-pressed="false" aria-label="빠른 모드" hidden disabled>${icons.zap}</button><button type="button" data-action="compare-arm-delete">삭제</button></div></section>`;
}
export function compareCandidates(rows,selected) {
 return rows.map(t=>`<label class="row"><input type="checkbox" data-compare-source="${esc(taskKey(t))}" ${selected.has(taskKey(t))?'checked':''}><span>${esc(goalLabel({seq:t.goal_seq,id:t.goal}))}/${esc(taskLabel(t))} · touches ${t.touches}</span></label>`).join('')||empty('비교 가능한 완료 Task가 없습니다');
}
export function limitsCard(limits) {
 return `<div class="settings-section" id="limits-section"><h2>병렬 수</h2><p>저장하면 다음 admission부터 적용됩니다. 낮춰도 진행 중인 Task는 멈추지 않습니다.</p><div class="row"><label for="max-parallel-tasks">max_parallel_tasks</label><input id="max-parallel-tasks" type="number" min="1" max="16" step="1" required value="${esc(limits?.max_parallel_tasks)}"><small class="save-status" data-save="limits" role="status"></small></div><p class="model-error" role="alert"></p></div>`;
}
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
// cacheReasons are the break reasons in the API's row-count order (§18.9).
export const cacheReasons=[['prefix','앞부분 변경'],['target','모델·계정 변경'],['gap_5_60','간격 5–60분'],['gap_60','간격 60분 이상'],['unknown','원인 불명']];
// cacheReport lists each recorded row key with its break reasons (§18.9).
// The collection start is reported even without rows in the chosen period, so an
// empty period is distinguishable from no records at all.
export function cacheReport(report) {
 if(report===null)return '<p role="status">불러오는 중…</p>';
 if(report?.error)return `<p class="error-text" role="alert">${esc(report.error)}</p>`;
 const rows=report?.rows||[];
 // The break total and its integer percentage both come from the same counts.
 const breaks=row=>cacheReasons.reduce((sum,[key])=>sum+(row.counts?.[key]||0),0);
 const count=(row,key)=>row.counts?.[key]||0;
 const percent=row=>count(row,'follows')>0?Math.round(breaks(row)*100/count(row,'follows'))+'%':'—';
 const head=`<tr><th>provider</th><th>이어진 응답</th><th>끊김</th>${cacheReasons.map(([,label])=>`<th>${label}</th>`).join('')}<th>5–60분 간격 적중</th></tr>`;
 const body=rows.map(row=>`<tr data-cache-row="${esc(row.provider+(row.ttl?'/'+row.ttl:''))}"><td>${esc(providerName(row.provider)+(row.ttl?` ${esc(cacheTTLName(row.ttl))}`:''))}</td><td>${esc(count(row,'follows'))}</td><td>${esc(breaks(row))} (${percent(row)})</td>${cacheReasons.map(([key])=>`<td>${esc(count(row,key))}</td>`).join('')}<td>${esc(count(row,'hit_5_60'))}</td></tr>`).join('');
 const table=rows.length?`<div class="budget-table"><table><thead>${head}</thead><tbody>${body}</tbody></table></div>`:'<p class="muted">이 기간에 기록이 없습니다</p>';
 return `${table}<small>집계 시작 ${report.since?timeTag(report.since):'—'} · Claude 1시간 행의 ‘5–60분 간격 적중’은 5분이었다면 만료됐을 응답이고, Claude 5분 행의 ‘간격 5–60분’ 끊김은 1시간이었다면 만료 전이었을 응답입니다.</small>`;
}
const cacheTTLName=ttl=>ttl==='5m'?'5분':ttl==='1h'?'1시간':ttl;
// cacheCard chooses the Claude cache time and shows the periods' continuity table.
export function cacheCard(cache,days='7',report=null) {
 const ttl=cache?.claude_ttl||'1h';
 const radio=(value,label)=>`<label><input type="radio" name="cache-ttl" value="${value}" data-cache ${ttl===value?'checked':''}>${label}</label>`;
 return `<section class="settings-section" id="cache-section"><div class="row"><h2>프롬프트 캐시</h2><small class="save-status" data-save="cache" role="status"></small></div><p>Claude 캐시 유지 시간입니다. 저장하면 다음 Claude 요청부터 씁니다. 쓰기 단가는 5분 1.25배·1시간 2배이고, 캐시를 읽으면 유지 시간이 다시 시작되므로 다음 요청이 5분 안에 오면 둘 다 적중합니다. 그 밖의 provider는 provider가 정합니다.</p><div class="row cache-ttl">${radio('5m','5분')}${radio('1h','1시간')}</div><p class="model-error" role="alert"></p><div class="row"><label>기간<select data-cache-days>${[['1','1일'],['7','7일'],['30','30일']].map(([value,label])=>`<option value="${value}" ${days===value?'selected':''}>${label}</option>`).join('')}</select></label></div><div data-cache-report>${cacheReport(report)}</div></section>`;
}
export function settings(data,tab) {
 // An old or unknown tab address opens the account screen (§18.9).
 const menus=[['accounts','Provider 계정'],['roles','Role·모델'],['execution','실행 설정'],['mcp','MCP'],['chat','대화'],['notify','알림'],['theme','테마']];
 if(!menus.some(([key])=>key===tab))tab='accounts';
 let body='';
 if (tab==='accounts') body=accountGroups(data)+judgeKeyCard(data.judge);
 if (tab==='mcp') body='<section class="settings-section" id="mcp-section"><h2>MCP</h2><p role="status">서버를 읽는 중…</p></section>';
 if (tab==='chat') body=assistantSettings(data.assistant);
 if (tab==='roles') body=shownModelsCard(data.models,data.models_shown||[],data.roles,data.windowEdits||{},data.effortEdits||{},data.savedModels||{},data.newModels||new Set(),data.modelsBusy||false,{search:data.modelsSearch,usedOnly:data.modelsUsedOnly})+roleCards({roles:data.roles,models:data.models,inherited:data.roles_inherited,accounts:data.accounts,shown:data.models_shown,saved:data.savedModels,windowEdits:data.windowEdits,collapsed:data.roleFolds,edited:data.roleEdited});
 if (tab==='notify') body=`<div class="settings-section"><h2>Telegram</h2><p>@BotFather의 토큰을 확인한 뒤 봇에게 개인 메시지를 보내세요.</p><label>봇 토큰<input id="telegram-token" type="password" autocomplete="off" placeholder="Bot token"></label><div class="key-actions"><button type="button" data-action="key-cancel" data-input="telegram-token">취소</button><button type="button" data-action="telegram-token">저장</button></div><div id="telegram-state">${telegramState(data.telegram)}</div></div>`+retroCard(data.retro);
 if (tab==='execution') body=limitsCard(data.limits)+cacheCard(data.cache,data.cacheDays,data.cacheReport)+budgetCard(data.budget);
 // Below 900px the menu folds into one disclosure that names the current tab (§18.9); the links stay
 // in the same nav so the desktop column and the anchor rules are one component.
 const current=menus.find(([key])=>key===tab)[1];
 return `<div class="settings-layout"><nav class="settings-nav" aria-label="설정 메뉴"><button type="button" class="settings-nav-toggle" data-settings-nav aria-controls="settings-links" aria-expanded="false">${esc(current)}${chevron(true)}</button><div class="settings-links" id="settings-links">${menus.map(([key,title])=>`<a href="/settings/${key}" class="${tab===key?'active':''}"${tab===key?' aria-current="page"':''}>${title}</a>`).join('')}</div></nav><div class="settings-body" data-settings-tab="${esc(tab)}">${body}</div></div>`;
}

export function menuKeys(event,menu,opener,close) {
 if(event.key==='Escape'){event.preventDefault();close();opener?.focus();return;}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key) || event.target.matches('input,select,textarea'))return;
 const items=[...menu.querySelectorAll('button:not(:disabled),[data-quota]')].filter(el=>!el.hidden);
 if(!items.length)return;
 event.preventDefault();
 const at=items.indexOf(document.activeElement);
 const index=event.key==='Home'?0:event.key==='End'?items.length-1:at<0?(event.key==='ArrowDown'?0:items.length-1):(at+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;
 items[index]?.focus();
}
