import assert from 'node:assert/strict';
import {boot,flush,run,$,document,body,storage,context,mediaDefaults,mediaChange,windowHandlers,overlayHandlers,Element} from './console_dom_fixture.mjs';

const overlay='(display-mode: window-controls-overlay)',standalone='(display-mode: standalone)';
let initialMoves=0;
const prepend=Element.prototype.prepend;
Element.prototype.prepend=function(node){if(node.id==='collapse')initialMoves++;return prepend.call(this,node);};
boot('http://fixture.invalid/tasks');await flush();
Element.prototype.prepend=prepend;assert.equal(initialMoves,0);
const collapse=$('collapse'),home=collapse.parentElement;
collapse.focus();
mediaChange(overlay,false);
assert.equal(collapse.parentElement,home);
assert.equal(document.activeElement,collapse,'an inactive query must not move the button');
mediaChange(overlay,true);
assert.equal($('toolbar-left').firstElementChild,collapse);
assert.equal(document.activeElement,collapse);
collapse.click();
assert.equal(body.classList.contains('collapsed'),true);
assert.equal(storage.get('sidebarFold'),'true');
assert.equal(collapse.getAttribute('aria-expanded'),'false');
collapse.click();
assert.equal(body.classList.contains('collapsed'),false);
assert.equal(storage.get('sidebarFold'),'false');
assert.equal(collapse.getAttribute('aria-expanded'),'true');
mediaChange(overlay,false);
assert.equal(collapse.parentElement,home);
assert.equal(collapse.nextElementSibling,$('quota-card'));
assert.equal(document.activeElement,collapse);
storage.set('sidebarFold','true');boot('http://fixture.invalid/tasks');await flush();
assert.equal(body.classList.contains('collapsed'),true);
assert.equal($('collapse').getAttribute('aria-expanded'),'false');
$('collapse').click();
console.log('PASS titlebar: same sidebar button moves only in overlay mode and retains focus, fold actions and saved state');

{
 const bar=$('filters'),counts=$('counts'),right=$('toolbar-right');
 bar.clientWidth=900;bar.bounds={width:902};bar.computedStyle={paddingLeft:'12px',paddingRight:'12px'};
 $('toolbar-left').bounds={width:400};counts.bounds={width:140};
 right.getBoundingClientRect=()=>({width:260+(counts.parentElement===right?140:0)+($('toolbar-more').hidden?0:28)});
 // Drive only the callbacks queued by the real change/geometry listeners, without a resize or direct fit call.
 let scheduled;
 const timeout=context.setTimeout,clear=context.clearTimeout;
 context.setTimeout=fn=>{scheduled=fn;return 1;};context.clearTimeout=()=>{scheduled=null;};
 const frame=async()=>{assert.equal(typeof scheduled,'function');const fn=scheduled;scheduled=null;fn();await flush();};
 bar.computedStyle.paddingRight='160px';mediaChange(overlay,true);await frame();
 assert.equal(counts.parentElement,$('toolbar-menu'));
 assert.equal($('toolbar-more').hidden,false);
 bar.computedStyle.paddingRight='12px';overlayHandlers.geometrychange({});await frame();
 assert.equal(counts.parentElement.id,right.id,'geometry change alone must retry expansion');
 bar.computedStyle.paddingRight='160px';overlayHandlers.geometrychange({});await frame();
 assert.equal(counts.parentElement.id,'toolbar-menu','geometry change alone must fold overflowing tools');
 bar.computedStyle.paddingRight='12px';mediaChange(overlay,false);await frame();
 assert.equal(counts.parentElement,right);
 assert.equal($('toolbar-more').hidden,true);
 context.setTimeout=timeout;context.clearTimeout=clear;
}
console.log('PASS titlebar: content width controls toolbar folding and expansion on mode and geometry changes');

function offer() {
 let choose,calls=0;
 const event={prevented:false,preventDefault(){this.prevented=true;},prompt(){calls++;return Promise.resolve();},userChoice:new Promise(resolve=>choose=resolve)};
 windowHandlers.beforeinstallprompt(event);
 assert.equal(event.prevented,true);
 return {event,choose,get calls(){return calls;}};
}
boot('http://fixture.invalid/tasks');await flush();
assert.equal($('app-install').hidden,true);
const first=offer();assert.equal($('app-install').hidden,false);
$('filters').clientWidth=300;$('toolbar-left').bounds={width:240};$('toolbar-right').bounds={width:160};$('app-install').bounds={width:28};
const timeout=context.setTimeout,clear=context.clearTimeout;let installFrame;
context.setTimeout=fn=>{installFrame=fn;return 1;};context.clearTimeout=()=>{installFrame=null;};
$('filters').resize();assert.equal(typeof installFrame,'function');installFrame();await flush();
context.setTimeout=timeout;context.clearTimeout=clear;
assert.equal($('app-install').parentElement.id,'toolbar-menu');assert.equal($('toolbar-more').hidden,false);
$('toolbar-more').click();assert.equal($('app-install').checkVisibility(),true);
$('app-install').click();$('app-install').click();await flush();
assert.equal(first.calls,1);
first.choose({outcome:'dismissed'});await flush();
assert.equal($('app-install').hidden,true);
$('app-install').click();assert.equal(first.calls,1);
const second=offer();assert.equal($('app-install').hidden,false);
$('app-install').click();await flush();second.choose({outcome:'accepted'});await flush();
assert.equal(second.calls,1);assert.equal($('app-install').hidden,true);
const last=offer();windowHandlers.appinstalled({});assert.equal($('app-install').hidden,true);
$('app-install').click();assert.equal(last.calls,0);
for(const mode of [standalone,overlay]) {
 mediaDefaults.set(mode,true);boot('http://fixture.invalid/tasks');await flush();
 const installed=offer();assert.equal($('app-install').hidden,true);assert.equal(installed.calls,0);
 mediaDefaults.delete(mode);
}
console.log('PASS titlebar: installation is event-gated, prompts once, clears after choice/install and stays hidden in app modes');

for(const mode of [null,standalone,overlay]) {
 if(mode)mediaDefaults.set(mode,true);
 boot('http://fixture.invalid/tasks');await flush();
 // Computed backgrounds are independent browser inputs here, not a test of CSS color values.
 Object.defineProperty($('filters'),'computedStyle',{get(){return {backgroundColor:document.documentElement.style['--bg']||(document.documentElement.dataset.scheme==='dark'?'rgb(20, 21, 22)':'rgb(240, 241, 242)')};}});
 const meta=document.querySelector('meta[name="theme-color"]');
 const synced=()=>assert.equal(meta.getAttribute('content'),context.getComputedStyle($('filters')).backgroundColor);
 run('selectTheme(V.themes.find(theme=>theme.scheme==="dark").id)');synced();
 $('theme').click();
 const card=$('theme-menu').querySelectorAll('.theme-card').find(card=>card.dataset.scheme==='light');
 assert.ok(card);$('theme-menu').dispatchEvent({type:'pointerover',target:card});synced();
 $('theme-menu').dispatchEvent({type:'pointerleave'});synced();
 run('Th.apply({base:"custom",scheme:"dark",vars:{"--bg":"rgb(35, 36, 37)"}})');synced();
 if(mode)mediaDefaults.delete(mode);
}
console.log('PASS titlebar: theme-color follows computed header background on apply, preview, restoration and editing in every window mode');
