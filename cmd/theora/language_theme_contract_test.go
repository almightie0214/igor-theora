package main

import (
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func TestLanguageTheme(t *testing.T) {
	testHome(t)
	dirs := make([]string, 0, 2)
	for _, code := range []string{"ko", "en"} {
		dir := consoleModuleDir(t, "console_dom_fixture.mjs")
		module := console.LanguageModule(code)
		writeTestFile(t, filepath.Join(dir, "console", "lang.js"), string(module))
		page, err := console.LanguagePage([]byte(mustConsoleAsset(t, "index.html")), code)
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(dir, "console", "index.html"), string(page))
		languageDetailFixture(t, dir, module)
		dirs = append(dirs, dir)
	}
	writeTestFile(t, filepath.Join(dirs[0], "language-theme.mjs"), languageThemeScenario)
	runConsoleBrowser(t, dirs[0], "language-theme.mjs", filepath.Join(dirs[1], "console_dom_fixture.mjs"))
}

const languageThemeScenario = `
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {pathToFileURL} from 'node:url';
const hangul=/[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/;
function translated(root,english) {
 assert.ok(root,'missing theme surface');
 if(!english)return;
 const copy=root.cloneNode(true);
 for(const node of copy.querySelectorAll('[data-user]'))node.remove();
 assert.doesNotMatch(copy.textContent,hangul);
 for(const node of [copy,...copy.querySelectorAll('*')])for(const key of ['aria-label','aria-description','title','placeholder','data-tip'])assert.doesNotMatch(node.getAttribute(key)||'',hangul,key);
}
async function scenario(url,english) {
 const {document,run,boot,flush,move}=await import(url.href);
 const q=selector=>document.querySelector(selector);
 const palette=()=>q('#theme-palette');
 // Supply the actual shipped declarations so source labels and palette choices render too.
 const css=await readFile(new URL('console/console.css',url),'utf8');
 const rules=[...css.matchAll(/(?:^|\n)([^{}\n]+)\{([^{}]*)\}/g)].filter(([,selector])=>selector.includes(':root')||selector.includes('[data-theme')||selector.includes('[data-scheme')).map(([,selector,body])=>{
  const vars=Object.fromEntries(body.split(';').filter(s=>s.includes(':')).map(s=>{const at=s.indexOf(':');return [s.slice(0,at).trim(),s.slice(at+1).trim()];}));
  return {selectorText:selector,style:Object.assign({length:Object.keys(vars).length,getPropertyValue:key=>vars[key]},Object.keys(vars))};
 });
 document.styleSheets={0:{cssRules:Object.assign({length:rules.length},rules)},length:1};
 boot('http://fixture.invalid/tasks');await flush();
 q('#theme').click();translated(q('#theme-menu'),english);
 assert.equal(q('#theme-menu').querySelectorAll('[data-theme]').length,28);
 q('[data-maker]').click();await flush();
 const editor=q('#theme-editor');translated(editor,english);
 assert.equal(q('#theme-name').value,english?'My theme':'나의 테마');
 const sample=q('.theme-sample');
 const partNodes=[sample,...sample.querySelectorAll('[data-part]')];
 assert.ok(partNodes.length>1);
 for(const node of partNodes) {
  assert.ok(node.getAttribute('aria-label'),node.dataset.part+' must have a part name');
  if(english)assert.doesNotMatch(node.getAttribute('aria-label'),hangul,node.dataset.part);
 }
 const blocked=sample.querySelector('[data-part="badge-blocked"]'),nameTag=q('.theme-sample-wrap [data-part-name]');
 const blockedName=english?'Blocked badge':'막힘 뱃지';
 assert.equal(blocked.getAttribute('aria-label'),blockedName);
 (blocked.querySelector('.dot')||blocked).dispatchEvent({type:'pointerover',bubbles:true});
 assert.equal(nameTag.hidden,false);assert.equal(nameTag.textContent,blockedName);
 blocked.dispatchEvent({type:'pointerout',bubbles:true});
 assert.equal(nameTag.hidden,true);assert.equal(nameTag.textContent,'');
 assert.equal(sample.querySelectorAll('.kind-chip').length,9);
 assert.equal(sample.querySelectorAll('th').length,2,'sample must use the real table header');
 const errors=sample.querySelectorAll('.kind-chip').map((node,index)=>node.classList.contains('kind-error')?index:null).filter(index=>index!==null);
 assert.deepEqual(errors,[7],'only the flag log is an error');
 for(const [id,labels] of [['effort',english?['Background','Fill','Ticks']:['배경','채움','눈금']],['side',english?['Background','Border']:['배경','테두리']]]) {
  sample.querySelector('[data-part="'+id+'"]').click();translated(q('#theme-part-menu'),english);
  assert.deepEqual(q('#theme-part-menu').querySelectorAll('.menu-label').map(n=>n.textContent),labels);
 }
 blocked.click();
 const menu=q('#theme-part-menu');translated(menu,english);
 assert.equal(menu.querySelector('[data-part-title]').textContent,blockedName);
 assert.deepEqual(menu.querySelectorAll('.menu-label').map(n=>n.textContent),english?['Background','Text','Icon']:['배경','글자','아이콘']);
 menu.querySelector('[data-role="--p-badge-blocked-bg"]').click();translated(palette(),english);
 assert.equal(palette().querySelector('[data-origin]').textContent,english?"Follows shared color 'Blocked background'":"공통 색 '막힘 바탕'을 따름");
 assert.equal(palette().querySelector('[data-shared]').textContent,english?'Change shared color':'공통 색 바꾸기');
 palette().querySelector('[data-shared]').click();translated(palette(),english);
 assert.equal(palette().querySelector('[data-palette-title]').textContent,english?'Shared color · Blocked background':'공통 색 · 막힘 바탕');
 palette().querySelector('[data-mode="direct"]').click();
 assert.ok(palette().querySelector('[data-color]'));translated(palette(),english);
 const before=document.documentElement.style.getPropertyValue('--blocked-bg');
 palette().hidePopover();menu.hidePopover();
 const openLink=()=>{sample.querySelector('[data-part="link"]').click();menu.querySelector('[data-role]').click();};
 for(const kind of ['import','link']) {
  openLink();palette().querySelector('[data-mode="'+kind+'"]').click();
  const note=q('[data-pick-note]');translated(note,english);
  assert.equal(note.hidden,false);
  assert.equal(note.textContent,kind==='import'?(english?'Click a part to pick its color · Esc to cancel':'가져올 부분을 누르세요 · Esc 취소'):(english?'Click a part to connect · Esc to cancel':'연결할 부분을 누르세요 · Esc 취소'));
  const primary=sample.querySelector('[data-part="primary"]');primary.dispatchEvent({type:'pointerover',bubbles:true});translated(nameTag,english);
  primary.click();translated(menu,english);
  assert.equal(menu.querySelector('[data-part-title]').textContent,kind==='import'?(english?'Color to pick · Primary button':'가져올 색 · 주 버튼'):(english?'Color to connect · Primary button':'연결할 색 · 주 버튼'));
  document.computedStyle=()=>({color:'lab(50 0 0)'});
  menu.querySelector('[data-role="--p-primary-bg"]').click();translated(palette(),english);
  if(kind==='import')assert.equal(palette().querySelector('[data-cycle]').textContent,english?'Cannot read the color':'색을 읽을 수 없습니다');
  else assert.equal(palette().querySelector('[data-origin]').textContent,english?'Connected · Primary button Background':'연결 · 주 버튼 배경');
  palette().hidePopover();menu.hidePopover();
 }
 sample.querySelector('[data-part="primary"]').click();menu.querySelector('[data-role="--p-primary-bg"]').click();translated(palette(),english);
 assert.equal(palette().querySelector('[data-followers]').textContent,english?'Also changes · Link Text':'같이 바뀜 · 링크 글자');
 palette().hidePopover();menu.hidePopover();delete document.computedStyle;

 translated(editor,english);
 q('[data-theme-copy]').click();await flush();translated(q('#toasts'),english);
 // A generated default is translated; a user's saved name and map are not.
 q('#theme-name').value='';q('[data-theme-save]').click();await flush();
 let saved=JSON.parse(run("localStorage.getItem('customThemes')"))[0];
 assert.equal(saved.name,english?'My theme':'나의 테마');
 translated(q('#theme-editor'),english);
 q('#theme-name').value='사용자 테마';q('[data-theme-save]').click();await flush();
 saved=JSON.parse(run("localStorage.getItem('customThemes')"))[0];
 assert.equal(saved.name,'사용자 테마');assert.equal(saved.vars['--blocked-bg'],before);
 await move('/settings/theme');assert.equal(q('#theme-name').value,'사용자 테마');
 translated(q('#theme-editor'),english);
 q('[data-theme-delete]').click();translated(q('[data-theme-delete]'),english);
 assert.equal(JSON.parse(run("localStorage.getItem('customThemes')")).length,1);
 q('[data-theme-delete]').click();await flush();
 assert.equal(run("localStorage.getItem('customThemes')"),'[]');
 run('remember("customThemes",'+JSON.stringify(JSON.stringify([{id:'custom-cycle',name:'Stored',base:'light',scheme:'light',vars:{'--text':'var(--bg-hover)','--bg-hover':'#ffffff'}}]))+');remember("theme","custom-cycle");');
 boot('http://fixture.invalid/settings/theme');await flush();
 q('.theme-sample [data-part="hover-row"]').click();q('#theme-part-menu [data-role]').click();
 palette().querySelector('[data-mode="auto"]').click();
 assert.equal(document.documentElement.style.getPropertyValue('--bg-hover'),'#ffffff');
 assert.equal(palette().querySelector('[data-cycle]').textContent,english?'Cycle':'순환');translated(palette(),english);
 console.log('PASS '+(english?'en':'ko')+' actual theme panel, editor, role menu/shared color, pointer label, sample table/9 log chips, direct palette, cycle, copy, default/custom name, two-step delete');
 return errors;
}
const ko=await scenario(new URL('./console_dom_fixture.mjs',import.meta.url),false);
const en=await scenario(pathToFileURL(process.argv[2]),true);
assert.deepEqual(en,ko,'sample error items differ between ko and en');
console.log('PASS ko/en sample error items match: '+JSON.stringify(en));
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped theme/views/table and CSS declarations, isolated DOM/API/localStorage; no native layout or color measurement');
`
