// No CSS engine and no operational data.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {document,run,flush,move,boot,V,apiOverrides,viewport,viewportEvent,mediaChange,mediaDefaults,writes} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id),q=s=>document.querySelector(s);
const row=key=>q(`[data-token="--${key}"]`),mode=(key,kind)=>row(key).querySelector(`[data-mode="${kind}"]`).click();
const inline=key=>document.documentElement.style.getPropertyValue('--'+key);
const locate=key=>row(key).querySelector('[data-locate]');
function emit(node,type,extra={}) {
 node.dispatchEvent({type,bubbles:true,target:node,relatedTarget:null,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;},...extra});
}
function change(node,value,type='change'){node.value=String(value);emit(node,type);}
const part=(key,field,value)=>change(row(key).querySelector(`[data-part="${field}"]`),value);
const choose=(key,color)=>{row(key).querySelector('[data-palette]').click();change($('theme-color-input'),color,'input');$('theme-palette').hidePopover();};
run("remember('customThemes','{broken');remember('theme','light');");
boot('http://fixture.invalid/tasks');await flush();
assert.equal(run('Th.customThemes().length'),0);
assert.equal(run('Th.themeRules().length'),0);
q('[data-maker]').click();await flush();assert.equal(run('route'),'/settings/theme');
assert.equal(run("localStorage.getItem('theme')"),'light');
assert.ok(q('.settings-nav a[href="/settings/theme"]'));
const basics=['bg','bg-sub','line','line-strong','text','text-sub','muted','accent','accent-text','accent-fill','on-accent','accent-ring'];
const states=['pending','ready','running','blocked','done','warn'];
const derived=['bg-hover','bg-active','accent-soft',...states.flatMap(s=>[s+'-bg',s+'-icon',s+'-label']),'log-read','log-edit','log-cmd','log-submit','log-flag','danger-text','danger-fill','add-text','del-text'];
const keys=[...basics,...states,...derived,'bg-group'];
assert.deepEqual(new Set(q('#theme-editor').querySelectorAll('[data-token]').map(n=>n.dataset.token)),new Set(keys.map(s=>'--'+s)));
for(const key of keys) {
 assert.ok(row(key).querySelector('.theme-color-name small').textContent,key+' usage');
 const label=key.endsWith('-label');
 assert.deepEqual(row(key).querySelectorAll('[data-mode]').map(n=>n.textContent),label?['자동','검정','흰색']:['자동','섞기','직접']);
 assert.equal(row(key).querySelector('[data-mode][aria-pressed=true]').textContent,'자동',key+' initial mode');
 assert.equal(locate(key).textContent,'쓰인 곳');assert.equal(locate(key).getAttribute('aria-pressed'),'false');
 assert.equal(row(key).querySelector('[data-palette]')===null,label,key+' palette opener');
 assert.ok(row(key).querySelector('[data-origin]').textContent,key+' value source');
 assert.equal(row(key).querySelector('.theme-color-controls').children.length,0,key+' automatic controls');
}
assert.equal(q('#theme-editor').querySelectorAll('details').length,0);
assert.equal(q('#theme-editor').querySelectorAll('summary').length,0);
assert.deepEqual(q('#theme-editor').querySelectorAll('.theme-color-group h3').map(n=>n.textContent),['바탕','선','글자','버튼','점·아이콘','뱃지','로그 태그']);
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
mode('accent','direct');
// A palette keeps partial input while its shared viewport anchor moves.
const directOpener=row('accent').querySelector('.theme-color-controls [data-palette]');directOpener.focus();directOpener.click();
const floatingPalette=$('theme-palette'),floatingInput=$('theme-color-input');
change(floatingInput,'#123','input');floatingInput.selectionStart=1;floatingInput.selectionEnd=3;
const themeWrites=writes.length;
for(const type of ['resize','scroll']) {
 viewport.height=480;viewport.offsetTop=24;viewportEvent(type);
 assert.equal($('theme-palette'),floatingPalette);assert.equal(floatingPalette.matches(':popover-open'),true);
 assert.equal($('theme-color-input'),floatingInput);assert.equal(floatingInput.value,'#123');
 assert.equal(floatingInput.selectionStart,1);assert.equal(floatingInput.selectionEnd,3);
 assert.equal(document.activeElement,floatingInput);assert.equal(writes.length,themeWrites);
}
change(floatingInput,'#123456','input');
const paletteEscape={type:'keydown',target:floatingInput,key:'Escape',defaultPrevented:false,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};
floatingPalette.dispatchEvent(paletteEscape);
assert.equal(paletteEscape.defaultPrevented,true);assert.equal(paletteEscape.stopped,true,'palette Escape escaped to the surrounding screen');
assert.equal(floatingPalette.matches(':popover-open'),false);
assert.equal(document.activeElement===row('accent').querySelector('.theme-color-controls [data-palette]'),true,'color input lost the direct-mode opener');assert.equal(document.activeElement.isConnected,true);
const paletteReturn=document.activeElement;floatingInput.focus();
assert.equal(document.activeElement,paletteReturn,'closed palette input accepted focus');
viewport.height=844;viewport.offsetTop=0;viewportEvent('resize');
assert.equal(inline('accent'),'#123456');
emit(q('.theme-sample a'),'click',{button:0,preventDefault(){this.defaultPrevented=true;}});await flush();assert.equal(inline('accent'),'#123456','sample link discarded the edit');
mode('ready-bg','mix');assert.equal(inline('ready-bg'),'color-mix(in srgb, var(--ready) 12%, transparent)');
part('ready-bg','from','--accent');part('ready-bg','amount',20);
assert.equal(inline('ready-bg'),'color-mix(in srgb, var(--accent) 20%, transparent)');
part('ready-bg','to','--bg');assert.equal(inline('ready-bg'),'color-mix(in srgb, var(--accent) 20%, var(--bg))');
for(const invalid of ['101','2.5']) {const before=inline('ready-bg');part('ready-bg','amount',invalid);assert.equal(inline('ready-bg'),before);}
part('ready-bg','to','transparent');
for(const [key,value] of [['hover',0],['active',32],['soft',25],['status-bg',40],['status-ink',50],['status-text',60]]) {
 change(q(`[data-ratio="--mix-${key}"]`),value,'input');assert.equal(inline('mix-'+key),value+'%');
}
assert.equal(inline('ready-bg'),'color-mix(in srgb, var(--accent) 20%, transparent)','slider overwrote explicit mix');
assert.equal(inline('accent'),'#123456');mode('ready-bg','auto');assert.equal(inline('ready-bg'),'');
mode('accent','mix');const beforeSelf=inline('accent');part('accent','from','--accent');assert.equal(inline('accent'),beforeSelf);assert.equal(row('accent').querySelector('[data-cycle]').textContent,'순환');
mode('bg-hover','mix');part('bg-hover','from','--accent');
const beforeCycle=inline('accent');part('accent','from','--bg-hover');assert.equal(inline('accent'),beforeCycle);
mode('accent','auto');choose('accent','#123456');
for(const type of ['pointerover','focusin']) {
 for(const [key,value] of [['accent','#123456'],['bg','']]) {
  emit(row(key),type);assert.equal(inline(key),value);
  emit(row(key),type==='pointerover'?'pointerout':'focusout');assert.equal(inline(key),value);
 }
}
locate('accent').click();assert.equal(inline('accent'),'#ff00ff');assert.equal(locate('accent').getAttribute('aria-pressed'),'true');
locate('bg').click();assert.equal(inline('accent'),'#123456');assert.equal(inline('bg'),'#ff00ff');assert.equal(locate('accent').getAttribute('aria-pressed'),'false');assert.equal(locate('bg').getAttribute('aria-pressed'),'true');
locate('bg').click();assert.equal(inline('bg'),'');assert.equal(locate('bg').getAttribute('aria-pressed'),'false');
locate('accent').click();
for(const kind of ['mix','auto','direct']) {mode('accent',kind);assert.equal(inline('accent'),'#ff00ff');assert.equal(locate('accent').getAttribute('aria-pressed'),'true');}
row('accent').querySelector('[data-palette]').click();assert.equal(inline('accent'),'#ff00ff');
change($('theme-color-input'),'#abcdef','input');$('theme-palette').hidePopover();
assert.equal(inline('accent'),'#ff00ff');assert.equal(locate('accent').getAttribute('aria-pressed'),'true');
locate('accent').click();assert.equal(inline('accent'),'#abcdef');assert.equal(locate('accent').getAttribute('aria-pressed'),'false');
choose('accent','#123456');locate('accent').click();
change($('theme-scheme'),'dark');assert.equal(document.documentElement.dataset.scheme,'dark');
$('theme-name').value='My Theme';q('[data-theme-copy]').click();await flush();
assert.match(run('copied'),/^\[data-theme=my-theme\]\{.*--accent:#123456;.*color-scheme:dark;\}$/);assert.equal(run('copied').includes('\n'),false);assert.equal(run('copied').includes('#ff00ff'),false);assert.equal(inline('accent'),'#ff00ff');assert.match($('toasts').textContent,/복사됨/);
q('[data-theme-save]').click();await flush();
const custom=JSON.parse(run("localStorage.getItem('customThemes')"))[0];
assert.match(custom.id,/^custom-[a-z0-9]+$/);assert.equal(custom.name,'My Theme');assert.equal(custom.base,'light');assert.equal(custom.scheme,'dark');assert.equal(custom.vars['--accent'],'#123456');assert.equal(custom.vars['--mix-hover'],'0%');assert.equal(custom.vars['--ready-bg'],undefined);assert.equal(Object.values(custom.vars).includes('#ff00ff'),false);
assert.equal(run("localStorage.getItem('theme')"),custom.id);
let cards=$('theme-menu').querySelectorAll('.theme-card');
assert.deepEqual(cards.slice(0,28).map(c=>c.dataset.theme),V.themes.map(t=>t.id));assert.equal(cards[28].dataset.custom,custom.id);assert.equal(cards[28].dataset.theme,'light');assert.equal(cards[28].dataset.scheme,'dark');assert.equal(cards[28].getAttribute('style'),null);assert.equal(cards[28].style.getPropertyValue('--accent'),'#123456');assert.equal(cards.at(-1).hasAttribute('data-maker'),true);
choose('accent','#abcdef');await move('/settings/theme');assert.equal(inline('accent'),'#123456');
choose('accent','#abcdef');locate('accent').click();assert.equal(inline('accent'),'#ff00ff');
const editingMenu=$('theme-menu');editingMenu.showPopover();emit(q('[data-theme="dark"]'),'pointerover');assert.equal(inline('accent'),'');
for(const fn of editingMenu.handlers.pointerleave||[])fn({target:editingMenu});assert.equal(inline('accent'),'#ff00ff','picker preview discarded locate toggle');
emit(q('[data-theme="dark"]'),'focusin');assert.equal(inline('accent'),'');
editingMenu.hidePopover();assert.equal(inline('accent'),'#ff00ff');assert.equal(locate('accent').getAttribute('aria-pressed'),'true');
apiOverrides.set('/api/settings',{accounts:[],roles:{},models:{}});
await move('/settings/accounts');assert.equal(inline('accent'),'#123456');apiOverrides.delete('/api/settings');
boot('http://fixture.invalid/settings/theme');await flush();assert.equal(document.documentElement.dataset.theme,'light');assert.equal(document.documentElement.dataset.scheme,'dark');assert.equal(inline('accent'),'#123456');assert.equal(q('[data-ratio="--mix-hover"]').value,'0');
$('theme-name').value='Renamed';choose('accent','#654321');q('[data-theme-save]').click();await flush();
assert.equal(JSON.parse(run("localStorage.getItem('customThemes')")).length,1);assert.equal(JSON.parse(run("localStorage.getItem('customThemes')"))[0].id,custom.id);assert.equal($('theme-name').value,'Renamed');
await move('/tasks');
const menu=$('theme-menu'),customCard=q('[data-custom]');$('theme').click();
emit(customCard,'pointerover');assert.equal(inline('accent'),'#654321');
q('[data-theme="dark"]').click();assert.equal(inline('accent'),'');assert.equal(document.documentElement.dataset.theme,'dark');
$('theme').click();emit(customCard,'focusin');assert.equal(inline('accent'),'#654321');assert.equal(document.documentElement.dataset.theme,'light');
for(const fn of menu.handlers.pointerleave||[])fn({target:menu});assert.equal(document.documentElement.dataset.theme,'dark');assert.equal(inline('accent'),'');
customCard.click();assert.equal(run("localStorage.getItem('theme')"),custom.id);assert.equal(inline('accent'),'#654321');
await move('/settings/theme');q('[data-theme-delete]').click();assert.equal(JSON.parse(run("localStorage.getItem('customThemes')")).length,1);assert.equal(q('[data-theme-delete]').classList.contains('theme-final'),true);
q('[data-theme-delete]').click();await flush();assert.equal(run("localStorage.getItem('customThemes')"),'[]');assert.equal(run("localStorage.getItem('theme')"),'light');assert.equal(document.documentElement.dataset.theme,'light');assert.equal(document.documentElement.dataset.scheme,'light');assert.equal(inline('accent'),'');assert.equal(q('[data-theme-delete]'),null);assert.equal(q('[data-custom]'),null);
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
const source=key=>row(key).querySelector('[data-origin]').textContent;
for(const [key,text] of [['warn-bg','경고 12% · 투명'],['warn-icon','경고 75% · 본문'],['bg-hover','본문 5% · 투명'],['log-edit','경고 바탕'],['accent-ring','강조색'],['bg-group','보조 배경 50% · 기본 배경'],['warn-label','본문'],['line','테마 값']])assert.equal(source(key),text,key+' value source');
change($('theme-scheme'),'dark');assert.equal(source('warn-bg'),'경고 18% · 투명','scheme change did not reread the dark declarations');
change($('theme-scheme'),'light');assert.equal(source('warn-bg'),'경고 12% · 투명');
change(q('[data-ratio="--mix-status-bg"]'),40,'input');assert.equal(source('warn-bg'),'경고 40% · 투명','ratio change left the value source stale');
mode('warn-bg','direct');assert.equal(source('warn-bg'),'');mode('warn-bg','auto');assert.equal(source('warn-bg'),'경고 40% · 투명','mode change left the value source stale');
mode('warn-label','black');assert.equal(inline('warn-label'),'#000000');
mode('warn-label','white');assert.equal(inline('warn-label'),'#ffffff');
mode('warn-label','auto');assert.equal(inline('warn-label'),'');
assert.equal(row('warn-label').querySelectorAll('[data-palette]').length,0);assert.equal(row('warn-label').querySelector('.theme-color-controls').children.length,0);
mode('text','mix');part('text','from','--bg');
const bgSource=source('bg');mode('bg','mix');
assert.equal(row('bg').querySelector('[data-cycle]').textContent,'순환');
assert.equal(row('bg').querySelector('[data-mode][aria-pressed=true]').textContent,'자동');
assert.equal(source('bg'),bgSource,'a rejected change rewrote the value source');
mode('text','auto');
mode('text','mix');const initialText=inline('text');part('text','from','--bg-hover');assert.equal(inline('text'),initialText,'cycle through automatic stylesheet declaration accepted');
mode('bg-hover','mix');part('bg-hover','from','--accent');part('text','from','--bg-hover');
const overriddenHover=inline('bg-hover');mode('bg-hover','auto');assert.equal(inline('bg-hover'),overriddenHover,'automatic mode reintroduced a cycle');
mode('text','auto');mode('bg-hover','auto');
mode('blocked-icon','mix');assert.equal(inline('blocked-icon'),'color-mix(in srgb, var(--blocked) 75%, var(--text))');mode('blocked-icon','auto');
mode('log-flag','mix');assert.equal(inline('log-flag'),'color-mix(in srgb, var(--blocked-bg) 100%, transparent)');assert.equal(row('log-flag').querySelector('[data-part="from"] [selected]').getAttribute('value'),'--blocked-bg');mode('log-flag','auto');
mode('bg-hover','direct');row('bg-hover').querySelector('.theme-color-controls [data-palette]').click();
$('theme-palette').querySelector('[data-color]').click();$('theme-palette').hidePopover();
assert.equal(document.activeElement===row('bg-hover').querySelector('.theme-color-head [data-palette]'),true,'mix swatch lost the palette action after removing direct controls');assert.equal(document.activeElement.isConnected,true);mode('bg-hover','auto');
choose('accent','#123456');row('accent').querySelector('.theme-color-controls [data-palette]').click();
const colors=$('theme-palette').querySelectorAll('[data-color]');assert.equal(colors.length,new Set(colors.map(b=>b.dataset.color)).size);assert.ok(colors.some(b=>b.dataset.color==='#5b5bd6'));assert.ok(colors.some(b=>b.dataset.color==='#7c7cf0'));
colors.find(b=>b.dataset.color==='#7c7cf0').click();assert.equal(inline('accent'),'#7c7cf0');$('theme-palette').hidePopover();
assert.equal(document.activeElement===row('accent').querySelector('.theme-color-controls [data-palette]'),true,'color swatch lost the direct-mode opener');assert.equal(document.activeElement.isConnected,true);
$('theme-name').value='Copied Base';q('[data-theme-copy]').click();await flush();
const base=rules.find(r=>r.selectorText.includes('[data-theme="light"]')).style;
for(const key of Array.from(base))if(key!=='--accent')assert.ok(run('copied').includes(key+':'+base.getPropertyValue(key)+';'),key+' missing from copied base');
assert.ok(run('copied').includes('--accent:#7c7cf0;'));assert.equal((run('copied').match(/--accent:/g)||[]).length,1,'copy did not overwrite base');
$('theme-name').value='123 Theme';q('[data-theme-copy]').click();await flush();assert.match(run('copied'),/^\[data-theme=theme-123-theme\]\{/);
assert.deepEqual($('theme-palette').querySelectorAll('input[type="color"]'),[]);
row('accent').querySelector('.theme-color-controls [data-palette]').click();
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
delete document.styleSheets;
await move('/tasks');run(`state.settings=null;state.settingsDirty=true;const themeFetch=fetch;let releaseThemeSettings;fetch=async(path,options)=>new URL(path,location).pathname==='/api/settings'?new Promise(resolve=>releaseThemeSettings=()=>resolve({ok:true,status:200,json:async()=>({accounts:[],roles:{},models:{}})})):themeFetch(path,options);`);
const reading=run("navigate('/settings/accounts')");await flush();assert.equal(run('typeof releaseThemeSettings'),'function');
await move('/settings/theme');choose('accent','#abcdef');const editingRow=row('accent');$('theme-name').value='Still editing';$('theme-name').focus();
run('releaseThemeSettings()');await reading;await flush();assert.equal(row('accent'),editingRow);assert.equal(inline('accent'),'#abcdef');assert.equal($('theme-name').value,'Still editing');assert.equal(document.activeElement,$('theme-name'));run('fetch=themeFetch');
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
console.log('PASS ConsoleTheme: every part appears exactly once with an accessible focus target, all shipped part tokens and 50 shared colors are reachable, nested badge pointer/focus feedback clears on exit; usage-grouped token rows without details, automatic value sources from the live declarations and their refresh after mode, ratio and scheme changes; badge label rows black/white/auto without a palette; direct/mix/auto, ratios including zero, invalid percentages and map/stylesheet cycle rollback; locate toggle; scheme, CSS clipboard with base declarations; CSSOM palette, HSV area drag with pointer capture and its end, hue/saturation/value rows and the hex field; custom save/overwrite, CSP-safe picker, preview/select/boot, ephemeral edits and two-step deletion');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped theme.js/console.js/views.js; isolated DOM/API and in-memory localStorage; native layout/CSS color computation NOT tested`);
