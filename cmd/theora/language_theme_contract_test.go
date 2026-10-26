package main

import (
	"path/filepath"
	"testing"
)

func TestLanguageTheme(t *testing.T) {
	testHome(t)
	dirs := make([]string, 0, 2)
	for _, code := range []string{"ko", "en"} {
		dir := consoleModuleDir(t, "console_dom_fixture.mjs")
		module := consoleLanguageModule(code)
		writeTestFile(t, filepath.Join(dir, "console", "lang.js"), string(module))
		page, err := consoleLanguagePage([]byte(mustConsoleAsset(t, "index.html")), code)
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
 const q=selector=>document.querySelector(selector),row=key=>q('[data-token="--'+key+'"]');
 const mode=(key,value)=>row(key).querySelector('[data-mode="'+value+'"]').click();
 function change(node,value) {
  node.value=value;
  for(let n=node;n;n=n.parentElement)for(const fn of n.handlers.change||[])fn({target:node});
 }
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
 for(const kind of ['mix','direct']) {
  mode('accent',kind);translated(row('accent'),english);
 }
 row('accent').querySelector('[data-palette]').click();
 assert.ok(q('#theme-palette').querySelector('[data-color]'));
 translated(q('#theme-palette'),english);q('#theme-palette').hidePopover();
 mode('accent','mix');
 const before=document.documentElement.style.getPropertyValue('--accent');
 change(row('accent').querySelector('[data-part="from"]'),'--accent');
 assert.equal(document.documentElement.style.getPropertyValue('--accent'),before,'cycle rejection changed across languages');
 assert.equal(row('accent').querySelector('[data-cycle]').textContent,english?'Cycle':'순환');
 translated(editor,english);
 q('[data-theme-copy]').click();await flush();translated(q('#toasts'),english);
 // A generated default is translated; a user's saved name and map are not.
 q('#theme-name').value='';q('[data-theme-save]').click();await flush();
 let saved=JSON.parse(run("localStorage.getItem('customThemes')"))[0];
 assert.equal(saved.name,english?'My theme':'나의 테마');
 translated(q('#theme-editor'),english);
 q('#theme-name').value='사용자 테마';q('[data-theme-save]').click();await flush();
 saved=JSON.parse(run("localStorage.getItem('customThemes')"))[0];
 assert.equal(saved.name,'사용자 테마');assert.equal(saved.vars['--accent'],before);
 await move('/settings/theme');assert.equal(q('#theme-name').value,'사용자 테마');
 translated(q('#theme-editor'),english);
 q('[data-theme-delete]').click();translated(q('[data-theme-delete]'),english);
 assert.equal(JSON.parse(run("localStorage.getItem('customThemes')")).length,1);
 q('[data-theme-delete]').click();await flush();
 assert.equal(run("localStorage.getItem('customThemes')"),'[]');
 console.log('PASS '+(english?'en':'ko')+' actual theme panel, editor, part names and pointer label, sample table/9 log chips, sources, mix/direct/palette, cycle, copy, default/custom name, two-step delete');
 return errors;
}
const ko=await scenario(new URL('./console_dom_fixture.mjs',import.meta.url),false);
const en=await scenario(pathToFileURL(process.argv[2]),true);
assert.deepEqual(en,ko,'sample error items differ between ko and en');
console.log('PASS ko/en sample error items match: '+JSON.stringify(en));
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped theme/views/table and CSS declarations, isolated DOM/API/localStorage; no native layout or color measurement');
`
