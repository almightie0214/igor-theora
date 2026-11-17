package console

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// This is the redraw boundary, not a replacement for a screen's interactions.
func TestConsoleFocusRestore(t *testing.T) {
	browser := consoleBrowserExecutable()
	if browser == "" {
		t.Skip("headless Chromium/Edge unavailable")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Security-Policy", IndexCSP())
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!doctype html><html lang="ko"><head><script type="module" src="/probe.js"></script><link rel="stylesheet" href="/static/webawesome/3.14.0/styles/themes/default.css"><link rel="stylesheet" href="/static/console.css"></head><body><section id="focus-case"><button>control</button></section><button id="outside">outside</button></body></html>`)
		case "/probe.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, consoleFocusProbe)
		case "/focus.js":
			w.Header().Set("Content-Type", "text/javascript")
			data, err := Files.ReadFile("console.js.d/16-focus.js")
			if err != nil {
				t.Error(err)
				return
			}
			fmt.Fprint(w, "const fail=error=>window.focusErrors.push(error.message);\n"+string(data)+"\nexport {keepFocus};")
		case "/static/lang.js":
			w.Header().Set("Content-Type", "text/javascript")
			w.Write(LanguageModule("ko"))
		default:
			ServeStatic(w, r, Files)
		}
	}))
	defer server.Close()
	runConsoleStateInteractions(t, browser, server.URL, consoleFocusInteractions)
}

const consoleFocusProbe = `
import {keepFocus} from '/focus.js';
window.focusErrors=[];window.focusCSP=[];
addEventListener('securitypolicyviolation',event=>focusCSP.push(event.violatedDirective));
const box=document.getElementById('focus-case'),outside=document.getElementById('outside');
const assert=(ok,message)=>{if(!ok)throw Error(message);};
const markup=tag=>tag==='wa-select'?'<wa-select data-control="x"><wa-option value="x">control</wa-option></wa-select>':'<'+tag+' data-control="x">control</'+tag+'>';
const focused=host=>document.activeElement===host && (host.localName==='wa-tab'?host.shadowRoot.activeElement===null:!!host.shadowRoot.activeElement);
try {
 // Registration can arrive after identity selection. The body is not the old
 // control: using the pre-paint active element as the async baseline would fail.
 box.firstElementChild.focus();let unregistered;
 const registration=keepFocus(box,()=>{box.innerHTML=markup('wa-button');unregistered=box.firstElementChild;},{first:()=>box.firstElementChild});
 assert(!unregistered.shadowRoot && document.activeElement===document.body,'unregistered target must wait');
 await import('/static/wa.js');await registration;
 assert(focused(unregistered),'registration restores the real shadow button');
 window.redraw=async tag=>{
  box.innerHTML=markup(tag);const old=box.firstElementChild;await old.updateComplete;old.focus();assert(focused(old),tag+' starts focused');
  const result=keepFocus(box,()=>box.innerHTML=markup(tag)),fresh=box.firstElementChild;
  assert(old!==fresh && !old.isConnected,tag+' really replaced');
  await result;assert(focused(fresh),tag+' restores its actual focus target');
  return {tag,inner:fresh.shadowRoot.activeElement?.localName||null};
 };
 window.holdRestore=async(surface='plain')=>{
  const control=markup('wa-button');
  box.hidden=false;box.inert=false;
  box.innerHTML=surface==='content'?'<div data-focus-surface>'+control+'</div>':surface==='body'?'<details open><summary>summary</summary><div>'+control+'</div></details>':surface==='summary'?'<details open><summary>'+control+'</summary><div>body</div></details>':control;
  const old=box.querySelector('wa-button');await old.updateComplete;old.focus();
  const fresh=document.createElement('wa-button');fresh.dataset.control='x';fresh.textContent='control';
  let release;const gate=new Promise(resolve=>release=resolve),schedule=fresh.scheduleUpdate.bind(fresh);
  fresh.scheduleUpdate=async()=>{await gate;return schedule();};
  const result=keepFocus(box,()=>old.replaceWith(fresh));
  assert(fresh.shadowRoot && !fresh.shadowRoot.querySelector('button'),'shadow exists before actual first render');
  assert(document.activeElement===document.body,'replacement dropped old focus');
  window.pendingFocus={fresh,release,result};
 };
 window.releaseRestore=async()=>{const {fresh,release,result}=pendingFocus;release();await result;await fresh.updateComplete;return {host:document.activeElement===fresh,inner:!!fresh.shadowRoot.activeElement,outside:document.activeElement===outside};};
 document.body.dataset.focusResult='ready';
} catch(error) {document.body.dataset.focusResult=error.stack;}
`

const consoleFocusInteractions = consoleBrowserCDP + `
try {
 const target=await call('Target.createTarget',{url:'about:blank'});
 session=(await call('Target.attachToTarget',{targetId:target.targetId,flatten:true})).sessionId;
 await call('Page.enable');
 const load=new Promise(resolve=>loaded=resolve);await call('Page.navigate',{url:process.argv[3]+'/'});await load;
 const ready=await evaluate("new Promise(resolve=>{const check=()=>{if(document.body.dataset.focusResult){observer.disconnect();resolve(document.body.dataset.focusResult);}};const observer=new MutationObserver(check);observer.observe(document.body,{attributes:true});check();})");
 assert.equal(ready,'ready');
 for(const [tag,inner] of [['wa-button','button'],['wa-input','input'],['wa-select','input'],['wa-tab',null]]) {
  const actual=await evaluate('redraw('+JSON.stringify(tag)+')');assert.deepEqual(actual,{tag,inner});
 }
 await evaluate('holdRestore()');
 assert.deepEqual(await evaluate('releaseRestore()'),{host:true,inner:true,outside:false},'real delayed first render restores shadow focus');
 await evaluate('holdRestore()');
 await call('Input.dispatchKeyEvent',{type:'keyDown',key:'Tab',code:'Tab',windowsVirtualKeyCode:9});
 await call('Input.dispatchKeyEvent',{type:'keyUp',key:'Tab',code:'Tab',windowsVirtualKeyCode:9});
 assert.equal(await evaluate("document.activeElement.id"),'outside','real Tab moves user focus while render waits');
 assert.deepEqual(await evaluate('releaseRestore()'),{host:false,inner:false,outside:true},'late restore must not steal user focus');
 for(const mutation of ['box.hidden=true','box.inert=true','pendingFocus.fresh.disabled=true','box.replaceChildren(pendingFocus.fresh.cloneNode(true))']) {
  await evaluate('holdRestore()');
  await evaluate("(()=>{const box=document.getElementById('focus-case');"+mutation+";})()");
  const actual=await evaluate('releaseRestore()');assert.equal(actual.host,false,mutation);assert.equal(actual.inner,false,mutation);
 }
 for(const [surface,hide,show,displayed,restored] of [
  ['content',"document.querySelector('[data-focus-surface]').style.contentVisibility='hidden'","document.querySelector('[data-focus-surface]').style.contentVisibility='visible'",false,false],
  ['body',"document.querySelector('details').open=false","document.querySelector('details').open=true",false,false],
  ['summary',"document.querySelector('details').open=false","document.querySelector('details').open=true",true,true]
 ]) {
  await evaluate('holdRestore('+JSON.stringify(surface)+')');
  await evaluate(hide);
  assert.equal(await evaluate('pendingFocus.fresh.checkVisibility({visibilityProperty:true})'),displayed,surface+' actual displayed state while render is pending');
  await evaluate(show);
  assert.deepEqual(await evaluate('releaseRestore()'),{host:restored,inner:restored,outside:false},surface+' hide/reopen does not resurrect a cancelled restore; summary remains visible');
 }
 assert.deepEqual(await evaluate('focusErrors'),[]);assert.deepEqual(await evaluate('focusCSP'),[]);
 assert.equal(await evaluate("performance.getEntriesByType('resource').every(e=>new URL(e.name).origin===location.origin)"),true,'no external resources');
 console.log('PASS real WA 3.14.0 focus boundary: registration, button/input/select shadow focus, nondelegating tab, delayed first render, real Tab cancellation, hidden/inert/disabled/replacement and unchanged CSP');
} finally {ws.close();}
`
