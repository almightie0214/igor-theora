// No CSS engine and no operational data.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {document,run,flush,move,boot,V,apiOverrides,viewport,viewportEvent,mediaChange,mediaDefaults,writes} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id),q=s=>document.querySelector(s);
const inline=key=>document.documentElement.style.getPropertyValue('--'+key);
function emit(node,type,extra={}) {
 const event={type,bubbles:true,target:node,relatedTarget:null,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;},...extra};
 node.dispatchEvent(event);return event;
}
function change(node,value,type='change'){node.value=String(value);emit(node,type);}
const node=id=>q('.theme-sample [data-part="'+id+'"]');
function closeSurfaces(){ $('theme-palette').hidePopover();$('theme-part-menu').hidePopover(); }
function openToken(key) {
 key='--'+key;
 const parts=JSON.parse(run('JSON.stringify(Th.parts)'));
 let entry=parts.find(p=>Object.values(p.roles).includes(key)),role=entry&&Object.entries(entry.roles).find(([,value])=>value===key)[0];
 if(!entry){entry=parts.find(p=>Object.values(p.roles).some(value=>defaults.get(value)==='var('+key+')'));role=Object.entries(entry.roles).find(([,value])=>defaults.get(value)==='var('+key+')')[0];}
 (entry.id==='base-bg'?q('.theme-sample'):node(entry.id)).click();
 const opener=$('theme-part-menu').querySelector('[data-role="'+entry.roles[role]+'"]');opener.click();
 if(entry.roles[role]!==key)$('theme-palette').querySelector('[data-shared]').click();
 return opener;
}
function mode(key,kind){openToken(key);$('theme-palette').querySelector('[data-mode="'+kind+'"]').click();}
function choose(key,color){mode(key,'direct');change($('theme-color-input'),color,'input');closeSurfaces();}
run("remember('customThemes','{broken');remember('theme','light');");
boot('http://fixture.invalid/tasks');await flush();
assert.equal(run('Th.customThemes().length'),0);
assert.equal(run('Th.themeRules().length'),0);
// Declarations come from the shipped stylesheet, not a second token graph.
const css=await readFile(new URL('console/console.css',import.meta.url),'utf8');
const rules=[...css.matchAll(/(?:^|\n)([^{}\n]+)\{([^{}]*)\}/g)].filter(([,selector])=>selector.includes(':root')||selector.includes('[data-theme')||selector.includes('[data-scheme')).map(([,selector,body])=>{
 const vars=Object.fromEntries(body.split(';').filter(s=>s.includes(':')).map(s=>{const at=s.indexOf(':');return [s.slice(0,at).trim(),s.slice(at+1).trim()];}));
 return {selectorText:selector.replace(/\[data-(theme|scheme)=([\w-]+)\]/g,'[data-$1="$2"]'),style:Object.assign({length:Object.keys(vars).length,getPropertyValue:key=>vars[key]},Object.keys(vars))};
});
document.styleSheets={0:{cssRules:Object.assign({length:rules.length},rules)},length:1};
const defaults=new Map();
for(const rule of Array.from(document.styleSheets[0].cssRules))for(const key of Array.from(rule.style))if(key.startsWith('--p-'))defaults.set(key,rule.style.getPropertyValue(key));
assert.ok(defaults.size>0,'the shipped part declarations must be loaded');
q('[data-maker]').click();await flush();assert.equal(run('route'),'/settings/theme');
assert.equal(run("localStorage.getItem('theme')"),'light');
assert.ok(q('.settings-nav a[href="/settings/theme"]'));
const basics=['bg','bg-sub','line','line-strong','text','text-sub','muted','accent','accent-text','accent-fill','on-accent','accent-ring'];
const states=['pending','ready','running','blocked','done','warn'];
const derived=['bg-hover','bg-active','accent-soft',...states.flatMap(s=>[s+'-bg',s+'-icon',s+'-label']),'log-read','log-edit','log-cmd','log-submit','log-flag','danger-text','danger-fill','add-text','del-text'];
const keys=[...basics,...states,...derived,'bg-group'];
const sample=q('.theme-sample'),sampleParts=JSON.parse(run('JSON.stringify(Th.parts)'));
const partNodes=[sample,...sample.querySelectorAll('[data-part]')];
assert.equal(sample.dataset.part,'base-bg');
assert.equal(new Set(sampleParts.map(p=>p.id)).size,sampleParts.length,'part identities must be distinct');
assert.deepEqual(new Set(partNodes.map(n=>n.dataset.part)),new Set(sampleParts.map(p=>p.id)));
for(const entry of sampleParts) {
 const nodes=partNodes.filter(n=>n.dataset.part===entry.id);
 assert.equal(nodes.length,1,entry.id+' must appear exactly once');
 assert.equal(nodes[0].getAttribute('aria-label'),entry.name,entry.id+' accessible name');
 assert.equal(nodes[0].getAttribute('tabindex'),'0',entry.id+' keyboard entry');
 nodes[0].focus();assert.equal(document.activeElement,nodes[0],entry.id+' accepts focus');
}
const badge=sample.querySelector('[data-part="badge-blocked"]'),running=sample.querySelector('[data-part="body"]');
assert.equal(badge.classList.contains('badge'),true);assert.equal(running.contains(badge),true);
const nameTag=q('.theme-sample-wrap [data-part-name]');
assert.equal(nameTag.hidden,true);assert.equal(nameTag.textContent,'');
for(const [enter,leave] of [['pointerover','pointerout'],['focusin','focusout']]) {
 emit(badge.querySelector('.dot')||badge,enter);
 assert.equal(badge.classList.contains('theme-part-hover'),true);
 assert.equal(running.classList.contains('theme-part-hover'),false,'the outer row must not replace the innermost part');
 assert.equal(sample.querySelectorAll('.theme-part-hover').length,1);
 assert.equal(nameTag.hidden,false);assert.equal(nameTag.textContent,'막힘 뱃지');
 emit(badge,leave);
 assert.equal(sample.querySelectorAll('.theme-part-hover').length,0);
 assert.equal(nameTag.hidden,true);assert.equal(nameTag.textContent,'');
}
emit(badge,'pointerover');emit(sample,'pointerleave');
assert.equal(sample.querySelectorAll('.theme-part-hover').length,0);assert.equal(nameTag.hidden,true);assert.equal(nameTag.textContent,'');
emit(sample.querySelector('.brand .lockup path'),'pointerover');
assert.equal(sample.querySelector('.theme-part-hover').dataset.part,'side');assert.equal(nameTag.textContent,'사이드바');
emit(sample.querySelector('.brand .lockup path'),'pointerout');
assert.equal(nameTag.hidden,true);assert.equal(nameTag.textContent,'');
assert.deepEqual(['pending','ready','running','blocked','done','warn'].map(state=>sample.querySelector(`[data-part="badge-${state}"]`).textContent),['대기','열림','실행 중','막힘','완료','경고']);
assert.deepEqual(sample.querySelectorAll('.kind-chip').map(n=>n.textContent),['구현','모델','기록','읽기','수정','명령','제출','지적','동작']);
const sampleRows=q('.theme-sample table').querySelectorAll('tr');
assert.equal(sampleRows.length,6);
assert.equal(sampleRows[0].querySelectorAll('th').length,2);
assert.equal(q('.theme-sample table').querySelectorAll('tr.group').length,1);
assert.equal(sampleRows[1].classList.contains('group'),true);
assert.equal(sampleRows[1].querySelector('td').getAttribute('colspan'),'2');
assert.ok(sampleRows[1].querySelector('.dot.running'));
assert.match(sampleRows[1].textContent,/실행 중/);
assert.equal(sampleRows[1].querySelector('.count').textContent,'4');
assert.equal(sampleRows[2].dataset.part,'running-row');
assert.equal(sampleRows[3].dataset.part,'hover-row');
assert.equal(sampleRows[4].classList.contains('theme-selected'),true);
assert.equal(sampleRows[4].classList.contains('selected'),true);
assert.match(sampleRows[5].textContent,/일반 행/);
assert.equal(q('#theme-editor').querySelectorAll('[data-ratio]').length,6);
assert.equal(q('[data-theme-delete]'),null);
// Both pointer and keyboard select the innermost part and expose its own roles.
for(const gesture of ['click','Enter',' ']) {
 if(gesture==='click')(badge.querySelector('svg')||badge).click();else {badge.focus();emit(badge,'keydown',{key:gesture});}
 const menu=$('theme-part-menu');assert.equal(menu.matches(':popover-open'),true);
 assert.equal(menu.querySelector('[data-part-title]').textContent,'막힘 뱃지');
 assert.deepEqual(menu.querySelectorAll('[data-role]').map(n=>n.dataset.role),['--p-badge-blocked-bg','--p-badge-blocked-text','--p-badge-blocked-icon']);
 assert.deepEqual(menu.querySelectorAll('.menu-label').map(n=>n.textContent),['배경','글자','아이콘']);
 emit(menu,'keydown',{key:'End'});assert.equal(document.activeElement,menu.querySelectorAll('[data-role]')[2]);
 emit(menu,'keydown',{key:'Home'});assert.equal(document.activeElement,menu.querySelector('[data-role]'));
 closeSurfaces();
}
node('chat-action').click();
assert.equal($('theme-part-menu').querySelector('[data-part-title]').textContent,'보내기 (Ctrl+Enter)');
assert.deepEqual($('theme-part-menu').querySelectorAll('[data-role]').map(n=>n.dataset.role),['--p-chat-action-icon']);
$('theme-part-menu').querySelector('[data-role="--p-chat-action-icon"]').click();
assert.equal($('theme-palette').querySelector('[data-origin]').textContent,"공통 색 '강조 글자'을 따름");
$('theme-palette').querySelector('[data-mode="direct"]').click();change($('theme-color-input'),'#123456','input');
assert.equal(inline('p-chat-action-icon'),'#123456');assert.equal(inline('accent-text'),'');
$('theme-palette').querySelector('[data-mode="auto"]').click();assert.equal(inline('p-chat-action-icon'),'');closeSurfaces();
node('chat-initial').click();
assert.equal($('theme-part-menu').querySelector('[data-part-title]').textContent,'대화 첫 글자');
assert.deepEqual($('theme-part-menu').querySelectorAll('[data-role]').map(n=>n.dataset.role),['--p-chat-initial-bg']);
$('theme-part-menu').querySelector('[data-role="--p-chat-initial-bg"]').click();
assert.equal($('theme-palette').querySelector('[data-origin]').textContent,"공통 색 '강조색'을 따름");
$('theme-palette').hidePopover();
closeSurfaces();
for(const [id,label,source] of [['chat-message','내 말풍선','선택 바탕'],['chat-answer','답 말풍선','보조 배경']]) {
 node(id).click();
 assert.equal($('theme-part-menu').querySelector('[data-part-title]').textContent,label);
 const role='--p-'+id+'-bg';
 assert.deepEqual($('theme-part-menu').querySelectorAll('[data-role]').map(n=>n.dataset.role),[role]);
 $('theme-part-menu').querySelector('[data-role]').click();
 assert.equal($('theme-palette').querySelector('[data-origin]').textContent,`공통 색 '${source}'을 따름`);
 assert.equal($('theme-palette').querySelector('[data-shared]').hidden,false);
 $('theme-palette').querySelector('[data-mode="direct"]').click();change($('theme-color-input'),'#123456','input');
 assert.equal(inline('p-'+id+'-bg'),'#123456');
 assert.equal(inline('p-'+(id==='chat-message'?'chat-answer':'chat-message')+'-bg'),'');
 $('theme-palette').querySelector('[data-mode="auto"]').click();assert.equal(inline('p-'+id+'-bg'),'');
 closeSurfaces();
}
node('chat-model-on').click();
assert.equal($('theme-part-menu').querySelector('[data-part-title]').textContent,'모델 · 선택됨');
assert.deepEqual($('theme-part-menu').querySelectorAll('[data-role]').map(n=>n.dataset.role),['--p-chat-model-on-bg']);
$('theme-part-menu').querySelector('[data-role]').click();
assert.equal($('theme-palette').querySelector('[data-origin]').textContent,"공통 색 '선택 바탕'을 따름");
$('theme-palette').querySelector('[data-mode="direct"]').click();change($('theme-color-input'),'#345678','input');
assert.equal(inline('p-chat-model-on-bg'),'#345678');assert.equal(inline('p-chat-on-bg'),'');closeSurfaces();
openToken('p-badge-blocked-bg');
assert.equal($('theme-palette').querySelector('[data-origin]').textContent,"공통 색 '막힘 바탕'을 따름");
assert.equal($('theme-palette').querySelector('[data-shared]').hidden,false);
$('theme-palette').querySelector('[data-mode="direct"]').click();
change($('theme-color-input'),'#123456','input');
assert.equal(inline('p-badge-blocked-bg'),'#123456');assert.equal(inline('blocked-bg'),'');
assert.equal($('theme-part-menu').querySelector('[data-role="--p-badge-blocked-bg"] [data-value]').textContent,'#123456');
const roleReturn=$('theme-part-menu').querySelector('[data-role="--p-badge-blocked-bg"]');
const floatingPalette=$('theme-palette'),floatingInput=$('theme-color-input');floatingInput.focus();
change(floatingInput,'#123','input');floatingInput.selectionStart=1;floatingInput.selectionEnd=3;
const themeWrites=writes.length;
for(const type of ['resize','scroll']) {
 viewport.height=480;viewport.offsetTop=24;viewportEvent(type);
 assert.equal($('theme-palette'),floatingPalette);assert.equal(floatingPalette.matches(':popover-open'),true);
 assert.equal($('theme-part-menu').matches(':popover-open'),true);
 assert.equal($('theme-color-input'),floatingInput);assert.equal(floatingInput.value,'#123');
 assert.equal(floatingInput.selectionStart,1);assert.equal(floatingInput.selectionEnd,3);
 assert.equal(document.activeElement,floatingInput);assert.equal(writes.length,themeWrites);
}
change(floatingInput,'#123456','input');
const paletteEscape=emit(floatingInput,'keydown',{key:'Escape'});
assert.equal(paletteEscape.defaultPrevented,true);assert.equal(paletteEscape.stopped,true,'palette Escape escaped to the surrounding screen');
assert.equal(floatingPalette.matches(':popover-open'),false);assert.equal($('theme-part-menu').matches(':popover-open'),true);
assert.equal(document.activeElement,roleReturn);assert.equal(document.activeElement.isConnected,true);
const paletteReturn=document.activeElement;floatingInput.focus();assert.equal(document.activeElement,paletteReturn,'closed palette input accepted focus');
emit(roleReturn,'keydown',{key:'Escape'});assert.equal($('theme-part-menu').matches(':popover-open'),false);assert.equal(document.activeElement,badge);
viewport.height=844;viewport.offsetTop=0;viewportEvent('resize');
const parentRole=openToken('p-badge-blocked-bg');parentRole.focus();emit(parentRole,'keydown',{key:'Escape'});
assert.equal(floatingPalette.matches(':popover-open'),false);assert.equal($('theme-part-menu').matches(':popover-open'),true,'Escape on the parent closed it before the palette');
$('theme-name').focus();emit($('theme-name'),'keydown',{key:'Escape'});assert.equal($('theme-part-menu').matches(':popover-open'),false);assert.equal(document.activeElement,badge);
q('#theme-name').click();assert.equal($('theme-palette').matches(':popover-open'),false);assert.equal($('theme-part-menu').matches(':popover-open'),false);
openToken('p-badge-blocked-text');
assert.deepEqual($('theme-palette').querySelectorAll('[data-mode]').map(n=>n.textContent),['자동','검정','흰색']);
assert.equal($('theme-palette').querySelector('[data-palette-body]').hidden,true);
for(const [kind,value] of [['black','#000000'],['white','#ffffff'],['auto','']]){ $('theme-palette').querySelector('[data-mode="'+kind+'"]').click();assert.equal(inline('p-badge-blocked-text'),value); }
mode('p-badge-blocked-bg','auto');$('theme-palette').querySelector('[data-shared]').click();
assert.equal($('theme-palette').querySelector('[data-palette-title]').textContent,'공통 색 · 막힘 바탕');
$('theme-palette').querySelector('[data-mode="direct"]').click();change($('theme-color-input'),'#abcdef','input');
assert.equal(inline('blocked-bg'),'#abcdef');assert.equal(inline('p-badge-blocked-bg'),'');
mode('blocked-bg','auto');choose('p-badge-blocked-bg','#123456');
openToken('p-backdrop-bg');assert.equal($('theme-palette').querySelector('[data-origin]').textContent,'기본값 rgb(0 0 0 / .32)');assert.equal($('theme-palette').querySelector('[data-shared]').hidden,true);
q('#theme-name').click();assert.equal($('theme-palette').matches(':popover-open'),false);assert.equal($('theme-part-menu').matches(':popover-open'),true);
q('#theme-name').click();assert.equal($('theme-part-menu').matches(':popover-open'),false);
for(const [key,value] of [['hover',0],['active',32],['soft',25],['status-bg',40],['status-ink',50],['status-text',60]]) {
 change(q('[data-ratio="--mix-'+key+'"]'),value,'input');assert.equal(inline('mix-'+key),value+'%');
}
choose('accent','#123456');
change($('theme-scheme'),'dark');assert.equal(document.documentElement.dataset.scheme,'dark');
$('theme-name').value='My Theme';q('[data-theme-copy]').click();await flush();
assert.match(run('copied'),/^\[data-theme=my-theme\]\{.*--accent:#123456;.*color-scheme:dark;.*\}$/);assert.equal(run('copied').includes('\n'),false);assert.equal(inline('accent'),'#123456');assert.match($('toasts').textContent,/복사됨/);
q('[data-theme-save]').click();await flush();
const custom=JSON.parse(run("localStorage.getItem('customThemes')"))[0];
assert.match(custom.id,/^custom-[a-z0-9]+$/);assert.equal(custom.name,'My Theme');assert.equal(custom.base,'light');assert.equal(custom.scheme,'dark');assert.equal(custom.vars['--accent'],'#123456');assert.equal(custom.vars['--mix-hover'],'0%');assert.equal(custom.vars['--ready-bg'],undefined);
assert.equal(run("localStorage.getItem('theme')"),custom.id);
let cards=$('theme-menu').querySelectorAll('.theme-card');
assert.deepEqual(cards.slice(0,28).map(c=>c.dataset.theme),V.themes.map(t=>t.id));assert.equal(cards[28].dataset.custom,custom.id);assert.equal(cards[28].dataset.theme,'light');assert.equal(cards[28].dataset.scheme,'dark');assert.equal(cards[28].getAttribute('style'),null);assert.equal(cards[28].style.getPropertyValue('--accent'),'#123456');assert.equal(cards.at(-1).hasAttribute('data-maker'),true);

assert.equal(custom.vars['--p-badge-blocked-bg'],'#123456');assert.equal(custom.vars['--blocked-bg'],undefined);
assert.equal(custom.vars['--p-chat-model-on-bg'],'#345678');
assert.deepEqual(Object.keys(custom.vars).sort(),['--accent','--mix-hover','--mix-active','--mix-soft','--mix-status-bg','--mix-status-ink','--mix-status-text','--p-badge-blocked-bg','--p-chat-model-on-bg'].sort(),'a part edit wrote other color tokens');
choose('accent','#abcdef');await move('/settings/theme');assert.equal(inline('accent'),'#123456');
choose('accent','#abcdef');
const editingMenu=$('theme-menu');editingMenu.show();await flush();emit(q('[data-theme="dark"]'),'pointerover');assert.equal(inline('accent'),'');
for(const fn of editingMenu.handlers.pointerleave||[])fn({target:editingMenu});assert.equal(inline('accent'),'#abcdef','picker preview discarded the edit map');
emit(q('[data-theme="dark"]'),'focusin');assert.equal(inline('accent'),'');
editingMenu.hide();await flush();assert.equal(inline('accent'),'#abcdef');
apiOverrides.set('/api/settings',{accounts:[],roles:{},models:{}});
await move('/settings/accounts');assert.equal(inline('accent'),'#123456');apiOverrides.delete('/api/settings');
boot('http://fixture.invalid/settings/theme');await flush();assert.equal(document.documentElement.dataset.theme,'light');assert.equal(document.documentElement.dataset.scheme,'dark');assert.equal(inline('accent'),'#123456');assert.equal(q('[data-ratio="--mix-hover"]').value,'0');

assert.equal(inline('p-badge-blocked-bg'),'#123456','saved part was lost on revisit');
assert.equal(inline('p-chat-model-on-bg'),'#345678','saved model selection color was lost on revisit');
$('theme-name').value='Renamed';choose('accent','#654321');q('[data-theme-save]').click();await flush();
assert.equal(JSON.parse(run("localStorage.getItem('customThemes')")).length,1);assert.equal(JSON.parse(run("localStorage.getItem('customThemes')"))[0].id,custom.id);assert.equal($('theme-name').value,'Renamed');
await move('/tasks');
const menu=$('theme-menu'),customCard=q('[data-custom]');$('theme').click();
emit(customCard,'pointerover');assert.equal(inline('accent'),'#654321');
q('[data-theme="dark"]').click();await flush();assert.equal(inline('accent'),'');assert.equal(document.documentElement.dataset.theme,'dark');
$('theme').click();emit(customCard,'focusin');assert.equal(inline('accent'),'#654321');assert.equal(document.documentElement.dataset.theme,'light');
for(const fn of menu.handlers.pointerleave||[])fn({target:menu});assert.equal(document.documentElement.dataset.theme,'dark');assert.equal(inline('accent'),'');
customCard.click();await flush();assert.equal(run("localStorage.getItem('theme')"),custom.id);assert.equal(inline('accent'),'#654321');
await move('/settings/theme');q('[data-theme-delete]').click();assert.equal(JSON.parse(run("localStorage.getItem('customThemes')")).length,1);assert.equal(q('[data-theme-delete]').classList.contains('theme-final'),true);
q('[data-theme-delete]').click();await flush();assert.equal(run("localStorage.getItem('customThemes')"),'[]');assert.equal(run("localStorage.getItem('theme')"),'light');assert.equal(document.documentElement.dataset.theme,'light');assert.equal(document.documentElement.dataset.scheme,'light');assert.equal(inline('accent'),'');assert.equal(q('[data-theme-delete]'),null);assert.equal(q('[data-custom]'),null);
const roles=new Set(sampleParts.flatMap(p=>Object.values(p.roles)));
for(const key of defaults.keys())assert.equal(roles.has(key),true,key+' has no selectable part role');
function checkPartRoles(entries) {
 for(const entry of entries)for(const key of Object.values(entry.roles))if(key.startsWith('--p-'))assert.ok(defaults.has(key),key+' has no declared part default');
}
for(const [entries,missing] of [[sampleParts,''],[[...sampleParts,{roles:{bg:'--p-unlisted-bg'}}],'--p-unlisted-bg']]) {
 if(missing)assert.throws(()=>checkPartRoles(entries),{message:missing+' has no declared part default'});
 else checkPartRoles(entries);
}
const reached=new Set([...roles].filter(key=>!key.startsWith('--p-')));
for(const key of roles)for(const match of (defaults.get(key)||'').matchAll(/var\((--[\w-]+)\)/g))reached.add(match[1]);
const colorKeys=[...keys,'danger-icon'];
assert.equal(colorKeys.length,50);
for(const key of colorKeys)assert.equal(reached.has('--'+key),true,key+' cannot be reached through a part');
await move('/settings/theme');
const source=key=>{openToken(key);return $('theme-palette').querySelector('[data-origin]').textContent;};
for(const [key,text] of [['warn-bg','경고 12% · 투명'],['warn-icon','경고 75% · 본문'],['bg-hover','본문 5% · 투명'],['log-edit','경고 바탕'],['accent-ring','강조색'],['bg-group','보조 배경 50% · 기본 배경'],['warn-label','본문'],['line','테마 값']])assert.equal(source(key),text,key+' value source');
openToken('warn-bg');change($('theme-scheme'),'dark');assert.equal($('theme-palette').querySelector('[data-origin]').textContent,'경고 18% · 투명','scheme change did not reread the dark declarations');
change($('theme-scheme'),'light');assert.equal(source('warn-bg'),'경고 12% · 투명');
change(q('[data-ratio="--mix-status-bg"]'),40,'input');assert.equal(source('warn-bg'),'경고 40% · 투명','ratio change left the value source stale');
mode('warn-bg','direct');assert.equal($('theme-palette').querySelector('[data-origin]').textContent,'');mode('warn-bg','auto');assert.equal(source('warn-bg'),'경고 40% · 투명','mode change left the value source stale');
choose('accent','#123456');const swatchOpener=openToken('accent');
const colors=$('theme-palette').querySelectorAll('[data-color]');assert.equal(colors.length,new Set(colors.map(b=>b.dataset.color)).size);assert.ok(colors.some(b=>b.dataset.color==='#5b5bd6'));assert.ok(colors.some(b=>b.dataset.color==='#7c7cf0'));
colors.find(b=>b.dataset.color==='#7c7cf0').click();assert.equal(inline('accent'),'#7c7cf0');$('theme-palette').hidePopover();
assert.equal(document.activeElement===swatchOpener,true,'color swatch lost the direct-mode opener');assert.equal(document.activeElement.isConnected,true);
$('theme-name').value='Copied Base';q('[data-theme-copy]').click();await flush();
const base=rules.find(r=>r.selectorText.includes('[data-theme="light"]')).style;
for(const key of Array.from(base))if(key!=='--accent')assert.ok(run('copied').includes(key+':'+base.getPropertyValue(key)+';'),key+' missing from copied base');
assert.ok(run('copied').includes('--accent:#7c7cf0;'));assert.equal((run('copied').match(/--accent:/g)||[]).length,1,'copy did not overwrite base');
$('theme-name').value='123 Theme';q('[data-theme-copy]').click();await flush();assert.match(run('copied'),/^\[data-theme=theme-123-theme\]\{/);
assert.deepEqual($('theme-palette').querySelectorAll('input[type="color"]'),[]);
openToken('accent');
const area=$('theme-palette').querySelector('[data-area]'),number=key=>$('theme-palette').querySelector(`input[type="number"][data-hsv="${key}"]`),picked=()=>['h','s','v'].map(key=>number(key).value);
const captured=[];area.setPointerCapture=id=>captured.push(id);area.getBoundingClientRect=()=>({left:0,top:0,width:200,height:160});
emit(area,'pointerdown',{button:0,pointerId:7,clientX:100,clientY:80,preventDefault(){}});
emit(area,'pointermove',{pointerId:7,clientX:200,clientY:0,preventDefault(){}});
assert.deepEqual(captured,[7],'the area did not capture the drag pointer');
assert.deepEqual(picked().slice(1),['100','100'],'the top right corner is not full saturation and value');
const dragged=inline('accent');emit(area,'pointerup',{pointerId:7});emit(area,'pointermove',{pointerId:7,clientX:0,clientY:160,preventDefault(){}});
assert.equal(inline('accent'),dragged,'pointermove after the drag ended still changed the color');
assert.deepEqual(picked().slice(1),['100','100']);
change($('theme-color-input'),'#123456','input');
assert.equal(inline('accent'),'#123456');assert.deepEqual(picked(),['210','79','34']);
change(number('h'),0,'input');
assert.equal(inline('accent'),'#561212','a hue change lost the unrounded saturation and value');assert.deepEqual(picked(),['0','79','34']);
change($('theme-color-input'),'#12','input');
assert.equal(inline('accent'),'#561212','an invalid hex value was applied');
$('theme-palette').hidePopover();
// Newly selected swatches are fixed direct colors, even when their roles have referenced or mixed defaults.
for(const [key,source,ratio] of [['p-badge-blocked-bg','blocked',63],['p-primary-bg','accent-fill',null],['p-chat-initial-bg','accent',null],['p-chat-message-bg','accent-soft',null],['p-chat-answer-bg','bg-sub',null],['blocked-bg','blocked',29],['accent-ring','accent',null]]) {
 mode(key,'direct');
 const swatch=$('theme-palette').querySelector('[data-color]');assert.ok(swatch,key+' needs a direct color choice');swatch.click();
 const pickedColor=inline(key);assert.match(pickedColor,/^#[\da-f]{6}$/i,key+' swatch stored a live declaration instead of a fixed color');
 assert.equal($('theme-color-input').value,pickedColor,key+' swatch did not update the hex field');
 closeSurfaces();
 if(ratio!==null)change(q('[data-ratio="--mix-status-bg"]'),ratio,'input');
 choose(source,'#010203');assert.equal(inline(source),'#010203');
 assert.equal(inline(key),pickedColor,key+' direct swatch followed a shared color or ratio change');
 mode(key,'auto');assert.equal(inline(key),'',key+' auto did not clear the direct choice');
 if(key==='p-chat-initial-bg')assert.equal($('theme-palette').querySelector('[data-origin]').textContent,"공통 색 '강조색'을 따름");
 mode(source,'auto');closeSurfaces();
}
// Existing mixed maps remain raw direct values; auto removal still validates the full declaration graph.
const storedMix='color-mix(in srgb, var(--accent) 20%, transparent)';
run('remember("customThemes",'+JSON.stringify(JSON.stringify([{id:'custom-old',name:'Stored',base:'light',scheme:'light',vars:{'--ready-bg':storedMix}}]))+');remember("theme","custom-old");');
boot('http://fixture.invalid/settings/theme');await flush();openToken('ready-bg');
assert.equal($('theme-palette').querySelector('[data-mode][aria-pressed="true"]').textContent,'직접');
assert.equal($('theme-palette').querySelector('[data-raw]').textContent,storedMix);assert.equal(inline('ready-bg'),storedMix);
change(q('[data-ratio="--mix-status-bg"]'),55,'input');assert.equal(inline('ready-bg'),storedMix,'ratio overwrote stored mix');
q('[data-theme-copy]').click();await flush();assert.ok(run('copied').includes('--ready-bg:'+storedMix+';'));
q('[data-theme-save]').click();await flush();assert.equal(JSON.parse(run("localStorage.getItem('customThemes')"))[0].vars['--ready-bg'],storedMix);
mode('ready-bg','auto');assert.equal(inline('ready-bg'),'');
run('remember("customThemes",'+JSON.stringify(JSON.stringify([{id:'custom-cycle',name:'Cycle',base:'light',scheme:'light',vars:{'--text':'var(--bg-hover)','--bg-hover':'#ffffff'}}]))+');remember("theme","custom-cycle");');
boot('http://fixture.invalid/settings/theme');await flush();mode('bg-hover','auto');
assert.equal(inline('bg-hover'),'#ffffff','auto reintroduced a stylesheet cycle');assert.equal($('theme-palette').querySelector('[data-cycle]').textContent,'순환');
assert.equal($('theme-palette').querySelector('[data-mode][aria-pressed="true"]').textContent,'직접');
await move('/tasks');run(`state.settings=null;state.settingsDirty=true;const themeFetch=fetch;let releaseThemeSettings;fetch=async(path,options)=>new URL(path,location).pathname==='/api/settings'?new Promise(resolve=>releaseThemeSettings=()=>resolve({ok:true,status:200,json:async()=>({accounts:[],roles:{},models:{}})})):themeFetch(path,options);`);
const reading=run("navigate('/settings/accounts')");await flush();assert.equal(run('typeof releaseThemeSettings'),'function');
await move('/settings/theme');choose('accent','#abcdef');const editingRow=q('.theme-sample');$('theme-name').value='Still editing';$('theme-name').focus();
run('releaseThemeSettings()');await reading;await flush();assert.equal(q('.theme-sample'),editingRow);assert.equal(inline('accent'),'#abcdef');assert.equal($('theme-name').value,'Still editing');assert.equal(document.activeElement,$('theme-name'));run('fetch=themeFetch');
{
 await move('/settings/theme');await flush();
 const toggle=()=>document.querySelector('[data-settings-nav]');
 assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal(toggle().textContent.includes('테마'),true,'the collapsed theme menu did not name its tab');
 choose('accent','#654321');
 $('theme-name').value='Menu and viewport';$('theme-name').selectionStart=4;$('theme-name').selectionEnd=9;$('theme-name').focus();
 const editor=$('theme-editor');
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 assert.equal(inline('accent'),'#654321','opening the menu reset the edited value');
 assert.equal($('theme-editor'),editor,'opening the menu rebuilt the theme editor');
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal(inline('accent'),'#654321','closing the menu reset the edited value');
 assert.equal($('theme-name').value,'Menu and viewport','closing the menu reset the name being edited');
 assert.equal(document.activeElement,$('theme-name'),'closing the menu dropped the editing focus');
 assert.equal($('theme-name').selectionStart,4,'closing the menu moved the caret');
 assert.equal($('theme-name').selectionEnd,9);
 const before=inline('accent');
 viewport.height=520;viewportEvent('resize');viewportEvent('scroll');
 assert.equal(inline('accent'),before,'a viewport change reset the edited value');
 assert.equal($('theme-editor'),editor,'a viewport change rebuilt the theme editor');
 assert.equal(inline('accent'),'#654321');
 assert.equal(document.activeElement,$('theme-name'),'a viewport change dropped the editing focus');
 mediaChange('(width < 689px)',true);mediaChange('(width < 689px)',false);
 assert.equal(inline('accent'),'#654321','a width change reset the edited value');
 assert.equal(document.activeElement,$('theme-name'),'a width change dropped the editing focus');
 mediaDefaults.clear();
 toggle().click();mode('accent','direct');choose('accent','#abcdef');
 assert.equal(inline('accent'),'#abcdef');
 toggle().click();assert.equal(inline('accent'),'#abcdef','the menu restored the saved theme over the edit');
 console.log('PASS ConsoleTheme menu and viewport continuity: the collapsed menu names the theme tab, opening and closing it and a visible-viewport or width change keep the edited value, the name, its selection and the focus, and the menu never restores the saved theme over the edit map');
}
// Computed color is a scripted browser boundary; CSS evaluation itself belongs to the browser.
run("remember('customThemes','[]');remember('theme','light');");
boot('http://fixture.invalid/settings/theme');await flush();
const palette=()=>$('theme-palette'),partMenu=()=>$('theme-part-menu');
const start=(key,kind)=>{openToken(key);palette().querySelector('[data-mode="'+kind+'"]').click();};
const selectSource=(id,key)=>{node(id).click();if(key)partMenu().querySelector('[data-role="--'+key+'"]').click();};
const colorReads=[],computedInputs=new Map([
 ['--p-backdrop-bg','rgba(0, 0, 0, 0.32)'],['--p-usage-bg','color(srgb 0 0 0 / 0)'],
 ['--p-ctx-warn-fill','color(srgb 0.2 0.4 0.6 / 0.5)'],['--p-graph-edge-line','lab(50 0 0)']
]);
const resolvedHex=key=>{
 const value=document.documentElement.style.getPropertyValue(key),alias=value.match(/^var\((--[\w-]+)\)$/);
 return alias?resolvedHex(alias[1]):value;
};
document.computedStyle=probe=>{
 const requested=probe.style.getPropertyValue('color');if(!requested)return {};
 const key=requested.match(/^var\((--[\w-]+)\)$/)?.[1];
 assert.ok(key,'the probe must read a token, not a reconstructed declaration');
 assert.equal(probe.isConnected,true,'computed colors need a connected probe');colorReads.push(key);
 const hex=resolvedHex(key);
 return {color:computedInputs.get(key)||(/^#[\da-f]{6}$/i.test(hex)?'rgb('+[1,3,5].map(at=>parseInt(hex.slice(at,at+2),16)).join(', ')+')':'unreadable')};
};
choose('p-primary-bg','#123456');
start('p-link-text','import');
assert.equal(palette().matches(':popover-open'),false);assert.equal(q('[data-pick-note]').hidden,false);
assert.equal(q('[data-pick-note]').textContent,'가져올 부분을 누르세요 · Esc 취소');
emit(node('primary'),'pointerover');assert.equal(q('[data-part-name]').textContent,'가져오기 · 주 버튼');
node('primary').click();assert.equal(partMenu().querySelector('[data-part-title]').textContent,'가져올 색 · 주 버튼');
emit(partMenu(),'keydown',{key:'End'});assert.equal(document.activeElement.dataset.role,'--p-primary-text');
emit(partMenu(),'keydown',{key:'Home'});assert.equal(document.activeElement.dataset.role,'--p-primary-bg');
partMenu().querySelector('[data-role="--p-primary-bg"]').click();
assert.equal(inline('p-link-text'),'#123456');assert.equal(inline('p-primary-bg'),'#123456');assert.equal(colorReads.at(-1),'--p-primary-bg');
assert.equal(palette().matches(':popover-open'),true);assert.equal(palette().querySelector('[data-palette-title]').textContent,'링크 · 글자');
assert.equal(palette().querySelector('[data-mode][aria-pressed="true"]').textContent,'직접');assert.equal($('theme-color-input').value,'#123456');
emit($('theme-color-input'),'keydown',{key:'Escape'});assert.equal(document.activeElement.dataset.role,'--p-link-text');assert.equal(document.activeElement.isConnected,true);closeSurfaces();
choose('p-primary-bg','#654321');assert.equal(inline('p-link-text'),'#123456','import followed a later source edit');
for(const [id,key,expected] of [
 ['backdrop',null,'color-mix(in srgb, #000000 32%, transparent)'],
 ['ctx-warn',null,'color-mix(in srgb, #336699 50%, transparent)'],
 ['usage','p-usage-bg','color-mix(in srgb, #000000 0%, transparent)']
]) {
 start('p-link-text','import');selectSource(id,key);
 assert.equal(inline('p-link-text'),expected);assert.equal(palette().matches(':popover-open'),true,'single-role source did not finish immediately');
 assert.equal(partMenu().querySelector('[data-part-title]').textContent,'링크');closeSurfaces();
}
// Cancellation must leave the whole map intact, both before and during source-role selection.
const map=()=>JSON.stringify(Object.entries(document.documentElement.style).filter(([key])=>key.startsWith('--')));
for(const kind of ['import','link'])for(const stage of ['part','role'])for(const cancel of ['Escape','outside']) {
 const before=map();start('p-link-text',kind);if(stage==='role')node('primary').click();
 if(cancel==='Escape'){const event=emit(document.activeElement,'keydown',{key:'Escape'});assert.equal(event.defaultPrevented,true);}else $('theme-name').click();
 assert.equal(map(),before,kind+' '+stage+' '+cancel+' changed the map');assert.equal(q('[data-pick-note]').hidden,true);
 assert.equal(partMenu().matches(':popover-open'),false);assert.equal(palette().matches(':popover-open'),false);
 node('primary').click();assert.equal(partMenu().querySelector('[data-part-title]').textContent,'주 버튼','cancellation left the source-picking mode active');closeSurfaces();
}
const beforeFailure=map();start('p-link-text','import');selectSource('graph-edge');
assert.equal(map(),beforeFailure);assert.equal(palette().querySelector('[data-cycle]').textContent,'색을 읽을 수 없습니다');closeSurfaces();
start('p-link-text','link');
const beforeShared=map();node('body').click();
assert.equal(map(),beforeShared);assert.equal(q('[data-pick-note]').hidden,false,'a shared part ended linking');assert.equal(partMenu().matches(':popover-open'),false);
selectSource('primary','p-primary-bg');
assert.equal(inline('p-link-text'),'var(--p-primary-bg)');assert.equal(inline('p-primary-bg'),'#654321');
assert.equal(palette().querySelector('[data-origin]').textContent,'연결 · 주 버튼 배경');
assert.equal(partMenu().querySelector('[data-value]').textContent,'연결 · 주 버튼 배경');closeSurfaces();
openToken('p-primary-bg');assert.equal(palette().querySelector('[data-followers]').textContent,'같이 바뀜 · 링크 글자');closeSurfaces();
choose('p-primary-bg','#abcdef');assert.equal(resolvedHex('--p-link-text'),'#abcdef');
// Consume the linked color through importing it into a third part after the source changes.
start('p-danger-text-text','import');selectSource('link');assert.equal(inline('p-danger-text-text'),'#abcdef');closeSurfaces();
start('p-primary-bg','link');const beforeCycle=map();selectSource('link');
assert.equal(map(),beforeCycle);assert.equal(palette().querySelector('[data-cycle]').textContent,'순환');closeSurfaces();
// Direct and auto both sever an existing link.
mode('p-link-text','direct');assert.equal(inline('p-link-text'),'#abcdef');closeSurfaces();
start('p-link-text','link');selectSource('primary','p-primary-bg');mode('p-link-text','auto');assert.equal(inline('p-link-text'),'');closeSurfaces();
openToken('accent-fill');assert.doesNotMatch(palette().querySelector('[data-followers]').textContent,/주 버튼 배경/);closeSurfaces();
mode('p-primary-bg','auto');openToken('accent-fill');assert.match(palette().querySelector('[data-followers]').textContent,/주 버튼 배경/);closeSurfaces();choose('p-primary-bg','#abcdef');
// Shared targets can import without acquiring a part-to-part link.
start('text','import');selectSource('primary','p-primary-bg');assert.equal(inline('text'),'#abcdef');assert.equal(inline('p-primary-bg'),'#abcdef');closeSurfaces();
for(const key of ['p-link-text','p-graph-edge-line','p-toast-info-icon','p-ctx-warn-fill','p-usage-crit-fill']){start(key,'link');selectSource('primary','p-primary-bg');closeSurfaces();}
openToken('p-primary-bg');assert.equal(palette().querySelector('[data-followers]').textContent,'같이 바뀜 · 컨텍스트 게이지(주의) 채움 · 사용량 표 막대(위험) 채움 · 링크 글자 · 정보 토스트 아이콘 아이콘 · 외 1곳');closeSurfaces();
delete document.computedStyle;
console.log('PASS ConsoleTheme import/link: target/source isolation, current computed RGB/sRGB and alpha copies, single-role source, cancellation at both stages, unreadable color, shared-source exclusion, links/followers, cycle rejection, auto/direct unlink and shared-target import');
console.log('PASS ConsoleTheme: sample roles by click/Enter/Space, isolated part edits and saved revisit, shared-color/literal sources, badge text modes, inner-first Escape/outside focus return; CSSOM palette/HSV, saved mixed values and auto cycle rejection, ratios, scheme, copy/save/delete and menu/viewport continuity');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped theme.js/console.js/views.js and CSS declarations; isolated DOM/API and in-memory localStorage; native layout/CSS color computation NOT tested`);
