// Shipped editor, picker and boot controller; no CSS engine or operational data.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {document,run,flush,move,boot,dispatch,V,apiOverrides} from './console_project_route_test.mjs';
const $=id=>document.getElementById(id),q=s=>document.querySelector(s);
const row=key=>q(`[data-token="--${key}"]`),mode=(key,kind)=>row(key).querySelector(`[data-mode="${kind}"]`).click();
const inline=key=>document.documentElement.style.getPropertyValue('--'+key);
const locate=key=>row(key).querySelector('[data-locate]');
function emit(node,type,extra={}) {
 const event={target:node,relatedTarget:null,...extra};
 for(let n=node;n;n=n.parentElement)for(const fn of n.handlers[type]||[])fn(event);
 dispatch(type,event);
}
function change(node,value,type='change'){node.value=String(value);emit(node,type);}
const part=(key,field,value)=>change(row(key).querySelector(`[data-part="${field}"]`),value);
const choose=(key,color)=>{row(key).querySelector('[data-palette]').click();change($('theme-color-input'),color,'input');$('theme-palette').hidePopover();};
run("remember('customThemes','{broken');remember('theme','light');");
boot('http://fixture.invalid/tasks');await flush();
assert.equal(run('Th.customThemes().length'),0);
assert.equal(run('Th.themeRules().length'),0);
// The maker card navigates without changing the selection.
q('[data-maker]').click();await flush();assert.equal(run('route'),'/settings/theme');
assert.equal(run("localStorage.getItem('theme')"),'light');
assert.ok(q('.settings-nav a[href="/settings/theme"]'));
const basics=['bg','bg-sub','line','line-strong','text','text-sub','muted','accent','accent-text','accent-fill','on-accent','accent-ring'];
const states=['pending','ready','running','blocked','done','warn'];
const derived=['bg-hover','bg-active','accent-soft',...states.flatMap(s=>[s+'-bg',s+'-icon']),'log-read','log-edit','log-cmd','log-submit','log-flag','danger-text','danger-fill','add-text','del-text'];
assert.deepEqual(new Set(q('#theme-editor').querySelectorAll('[data-token]').map(n=>n.dataset.token)),new Set([...basics,...states,...derived].map(s=>'--'+s)));
for(const key of [...basics,...states,...derived]) {
 assert.ok(row(key).querySelector('small').textContent,key+' usage');
 assert.deepEqual(row(key).querySelectorAll('[data-mode]').map(n=>n.textContent),['자동','섞기','직접']);
 assert.equal(locate(key).textContent,'쓰인 곳');assert.equal(locate(key).getAttribute('aria-pressed'),'false');
}
assert.deepEqual(q('#theme-editor').querySelectorAll('summary').map(n=>n.textContent),['파생 2','파생 1','파생 2','파생 3','파생 3','파생 6','파생 4','파생 3']);
assert.deepEqual(q('.theme-sample').querySelector('.row').querySelectorAll('.badge').map(n=>n.textContent),['대기','읽기·시작','실행 중','막힘','완료','경고']);
assert.deepEqual(q('.theme-sample').querySelectorAll('.kind-chip').map(n=>n.textContent),['읽기','수정','명령','제출','지적']);
const sampleRows=q('.theme-sample table').querySelectorAll('tr');
assert.equal(sampleRows.length,4);
assert.equal(sampleRows[0].querySelectorAll('th').length,2);
assert.equal(q('.theme-sample table').querySelectorAll('tr.group').length,1);
assert.equal(sampleRows[1].classList.contains('group'),true);
assert.equal(sampleRows[1].querySelector('td').getAttribute('colspan'),'2');
assert.ok(sampleRows[1].querySelector('.dot.running'));
assert.match(sampleRows[1].textContent,/실행 중/);
assert.equal(sampleRows[1].querySelector('.count').textContent,'1');
assert.match(sampleRows[2].textContent,/일반 행/);
assert.equal(sampleRows[3].classList.contains('theme-selected'),true);
assert.equal(q('#theme-editor').querySelectorAll('[data-ratio]').length,6);
assert.equal(q('[data-theme-delete]'),null);
mode('accent','direct');
// Native Esc closes the popover via toggle; model that boundary, not browser key handling.
const directOpener=row('accent').querySelector('.theme-color-controls [data-palette]');directOpener.focus();directOpener.click();
change($('theme-color-input'),'#123456','input');$('theme-palette').hidePopover();
assert.equal(document.activeElement===row('accent').querySelector('.theme-color-controls [data-palette]'),true,'color input lost the direct-mode opener');assert.equal(document.activeElement.isConnected,true);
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
// All mutations must reject cycles, not just one disallowed dropdown choice.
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
// Unsaved edits are ephemeral even when leaving to another settings tab.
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
const menu=$('theme-menu'),customCard=q('[data-custom]');
emit(customCard,'pointerover');assert.equal(inline('accent'),'#654321');
q('[data-theme="dark"]').click();assert.equal(inline('accent'),'');assert.equal(document.documentElement.dataset.theme,'dark');
emit(customCard,'focusin');assert.equal(inline('accent'),'#654321');assert.equal(document.documentElement.dataset.theme,'light');
for(const fn of menu.handlers.pointerleave||[])fn({target:menu});assert.equal(document.documentElement.dataset.theme,'dark');assert.equal(inline('accent'),'');
customCard.click();assert.equal(run("localStorage.getItem('theme')"),custom.id);assert.equal(inline('accent'),'#654321');
await move('/settings/theme');q('[data-theme-delete]').click();assert.equal(JSON.parse(run("localStorage.getItem('customThemes')")).length,1);assert.equal(q('[data-theme-delete]').classList.contains('theme-final'),true);
q('[data-theme-delete]').click();await flush();assert.equal(run("localStorage.getItem('customThemes')"),'[]');assert.equal(run("localStorage.getItem('theme')"),'light');assert.equal(document.documentElement.dataset.theme,'light');assert.equal(document.documentElement.dataset.scheme,'light');assert.equal(inline('accent'),'');assert.equal(q('[data-theme-delete]'),null);assert.equal(q('[data-custom]'),null);
// Supply CSSOM-shaped declarations from the shipped stylesheet, not a second token graph.
const css=await readFile(new URL('console/console.css',import.meta.url),'utf8');
// Table paint contracts: declarations only; native rendering is checked after landing.
const cssBlocks=[...css.matchAll(/(?:^|\n)([^{}\n]+)\{([^{}]*)\}/g)];
const tableStyle=selector=>Object.assign({},...cssBlocks.filter(([,s])=>s.split(',').includes(selector)).map(([,s,body])=>Object.fromEntries(body.split(';').filter(Boolean).map(d=>{const at=d.indexOf(':');return [d.slice(0,at).trim(),d.slice(at+1).trim()];}))));
assert.equal(tableStyle('[data-theme]')['--bg-group'],'color-mix(in srgb, var(--bg-sub) 50%, var(--bg))');
assert.equal(tableStyle('tr.group td').background,'var(--bg-group)');
assert.equal(tableStyle('th').background,'var(--bg-sub)');
for(const selector of ['tr.selected','tr[data-task].selected','.theme-sample .theme-selected']) {
 const style=tableStyle(selector);
 assert.equal(style.outline,'1px solid var(--accent-ring)',selector);
 assert.equal(style['outline-offset'],'-1px',selector);
 assert.equal(style['box-shadow'],undefined,selector);
}
for(const selector of ['tr.selected:focus-visible','tr[data-task].selected:focus-visible','tr[tabindex]:focus-visible']) {
 const style=tableStyle(selector);
 assert.equal(style.outline,'2px solid var(--accent-ring)',selector);
 assert.equal(style['outline-offset'],selector==='tr[tabindex]:focus-visible'?'2px':'-2px',selector);
}
const rules=cssBlocks.filter(([,selector])=>selector.includes(':root')||selector.includes('[data-theme')||selector.includes('[data-scheme')).map(([,selector,body])=>{
 const vars=Object.fromEntries(body.split(';').filter(s=>s.includes(':')).map(s=>{const at=s.indexOf(':');return [s.slice(0,at).trim(),s.slice(at+1).trim()];}));
 return {selectorText:selector.replace(/\[data-(theme|scheme)=([\w-]+)\]/g,'[data-$1="$2"]'),style:Object.assign({length:Object.keys(vars).length,getPropertyValue:key=>vars[key]},Object.keys(vars))};
});
document.styleSheets={0:{cssRules:Object.assign({length:rules.length},rules)},length:1};
await move('/settings/theme');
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
delete document.styleSheets;
// A settings request begun on another tab must not replace the local editor.
await move('/tasks');run(`state.settings=null;state.settingsDirty=true;const themeFetch=fetch;let releaseThemeSettings;fetch=async(path,options)=>new URL(path,location).pathname==='/api/settings'?new Promise(resolve=>releaseThemeSettings=()=>resolve({ok:true,status:200,json:async()=>({accounts:[],roles:{},models:{}})})):themeFetch(path,options);`);
const reading=run("navigate('/settings/accounts')");await flush();assert.equal(run('typeof releaseThemeSettings'),'function');
await move('/settings/theme');choose('accent','#abcdef');const editingRow=row('accent');$('theme-name').value='Still editing';$('theme-name').focus();
run('releaseThemeSettings()');await reading;await flush();assert.equal(row('accent'),editingRow);assert.equal(inline('accent'),'#abcdef');assert.equal($('theme-name').value,'Still editing');assert.equal(document.activeElement,$('theme-name'));run('fetch=themeFetch');
console.log('PASS ConsoleTheme: semantic token rows and derived groups; direct/mix/auto, ratios including zero, invalid percentages and map/stylesheet cycle rollback; locate toggle; scheme, CSS clipboard with base declarations; CSSOM palette; custom save/overwrite, CSP-safe picker, preview/select/boot, ephemeral edits and two-step deletion');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped theme.js/console.js/views.js; isolated DOM/API and in-memory localStorage; native layout/CSS color computation NOT tested`);
