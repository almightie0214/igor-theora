import assert from 'node:assert/strict';
import * as F from './console_dom_fixture.mjs';
const {boot,flush,document,run,Element}=F;
boot('http://fixture.invalid/tasks');await flush();
const box=new Element('div');box.id='focus-case';document.body.append(box);
const alternative=new Element('button');alternative.id='focus-alternative';document.body.append(alternative);
const last=new Element('button');last.id='focus-last';document.body.append(last);
const control='<button data-new-control="x">control</button>';
const waControl=F.V.smallButton('control','data-new-control="x"');
const options='{others:["#missing-focus",()=>document.getElementById("focus-alternative"),"#focus-last"]}';
const cases=[
 {name:'Web Awesome host is a restored control',before:waControl,after:waControl,focus:'wa-button',target:'wa-button'},
 {name:'disabled Web Awesome candidate uses alternatives',before:waControl,after:F.V.smallButton('control','data-new-control="x" disabled'),focus:'wa-button',target:alternative,options},
 {name:'disabled fieldset excludes Web Awesome candidate',before:waControl,after:'<fieldset disabled>'+waControl+'</fieldset>',focus:'wa-button',target:alternative,options},
 {name:'native input restores immediately',before:'<input data-field="x">',after:'<input data-field="x">',focus:'input',target:'input'},
 {name:'native textarea restores immediately',before:'<textarea data-field="x">draft</textarea>',after:'<textarea data-field="x">draft</textarea>',focus:'textarea',target:'textarea'},
 {name:'text reading target restores immediately',before:'<span data-read="x" tabindex="0">text</span>',after:'<span data-read="x" tabindex="0">text</span>',focus:'span',target:'span'},
 {name:'WA tab focuses its host without a delegation contract',before:'<wa-tab data-field="x" tabindex="0">tab</wa-tab>',after:'<wa-tab data-field="x" tabindex="0">tab</wa-tab>',focus:'wa-tab',target:'wa-tab'},
 {name:'noninteractive WA is not made focusable',before:'<div data-row="r" tabindex="-1">'+control+'</div>',after:'<div data-row="r" tabindex="-1"><wa-badge data-new-control="x">text</wa-badge></div>',focus:'button',target:'[data-row]'},
 {name:'new data key without a screen-specific list',before:control,after:control,focus:'button',target:'button'},
 {name:'unkeyed button ordinal within its keyed row',before:'<div data-row="r" tabindex="-1"><button class="order-handle">first</button><button class="order-handle">second</button></div>',after:'<div data-row="r" tabindex="-1"><button class="other">other</button><button class="order-handle">first</button><button class="order-handle">second</button></div>',focus:'.order-handle',index:1,target:'.order-handle',targetIndex:1},
 {name:'display-only tooltip value changes',before:'<button data-new-control="x" data-tip="before">control</button>',after:'<button data-new-control="x" data-tip="after">control</button>',focus:'button',target:'button'},
 {name:'a missing group cannot redirect to the same leaf key in another group',before:'<div data-g="a">'+control+'</div><div data-g="b">'+control+'</div>',after:'<div data-g="b">'+control+'</div>',focus:'[data-g="a"] button',target:alternative,options},
 {name:'missing control returns to its surviving keyed row',before:'<div data-row="r" tabindex="-1">'+control+'</div>',after:'<div data-row="r" tabindex="-1"></div>',focus:'button',target:'[data-row]'},
 {name:'disabled fieldset control returns to its keyed row',before:'<div data-row="r" tabindex="-1"><fieldset>'+control+'</fieldset></div>',after:'<div data-row="r" tabindex="-1"><fieldset disabled>'+control+'</fieldset></div>',focus:'button',target:'[data-row]'},
 {name:'disabled control without a focusable row uses alternatives',before:'<div data-row="r"><fieldset>'+control+'</fieldset></div>',after:'<div data-row="r"><fieldset disabled>'+control+'</fieldset></div>',focus:'button',target:alternative,options},
 {name:'all ancestors gone uses the first existing alternative',before:'<div data-row="r">'+control+'</div>',after:'',focus:'button',target:alternative,options},
 {name:'first overrides an existing same-key control',before:control,after:control,focus:'button',target:last,options:'{first:()=>document.getElementById("focus-last"),others:["#focus-alternative"]}'},
 {name:'outside focus is unchanged while painting still runs',before:control,after:control,focus:alternative,target:alternative},
 {name:'no candidate leaves the browser focus drop unchanged',before:control,after:'<p>empty</p>',focus:'button',target:document.body},
];
for(const tag of ['wa-input','wa-select','wa-textarea']) {
 const field=`<${tag} data-new-control="x" value="draft"></${tag}>`;
 cases.push(
  {name:tag+' host is a restored control',before:field,after:field,focus:tag,target:tag},
  {name:tag+' disabled host uses alternatives',before:field,after:`<${tag} data-new-control="x" disabled></${tag}>`,focus:tag,target:alternative,options},
  {name:tag+' inside disabled fieldset uses alternatives',before:field,after:'<fieldset disabled>'+field+'</fieldset>',focus:tag,target:alternative,options},
  {name:tag+' hidden host uses alternatives',before:field,after:'<div hidden>'+field+'</div>',focus:tag,target:alternative,options}
 );
}
for(const row of cases){
 box.innerHTML=row.before;
 const old=typeof row.focus==='string'?box.querySelectorAll(row.focus)[row.index||0]:row.focus;
 assert.ok(old,row.name+' starts with a real focus target');old.focus();assert.equal(document.activeElement,old,row.name+' starts focused');
 F.context.focusPaints=0;
 run(`keepFocus(document.getElementById('focus-case'),()=>{focusPaints++;document.getElementById('focus-case').innerHTML=${JSON.stringify(row.after)};},${row.options||'{}'})`);
 const target=typeof row.target==='string'?box.querySelectorAll(row.target)[row.targetIndex||0]:row.target;
 assert.equal(run('focusPaints'),1,row.name+' paints exactly once');
 if(target?.tagName.startsWith('WA-'))await flush();
 assert.ok(document.activeElement===target,row.name);
 if(box.contains(old)===false&&old!==alternative){assert.equal(old.isConnected,false,row.name+' removed its previous target');assert.notEqual(document.activeElement,old,row.name+' did not keep a detached node');}
 if(box.contains(target)){assert.notEqual(target,old,row.name+' focuses a new node');assert.equal(target.focusOptions?.preventScroll,true,row.name+' prevents scrolling');}
}

// The table observer must decorate the old real report before capture; its row index changes with the preceding provider's model count.
run('state.snapshot.providers=[{id:"codex",name:"Codex"},{id:"claude",name:"Claude"}]');
const report=count=>({since:null,rows:[...Array.from({length:count},(_,i)=>({provider:'codex',model:'m'+i,counts:{},effect:null})),{provider:'claude',model:'c',counts:{},effect:null}]});
box.innerHTML=F.V.cacheReport(report(1));await flush();
const oldControl=box.querySelector('[data-cache-row="claude/c"] .read-expand'),oldGroup=oldControl.closest('tr');
assert.ok(oldGroup.hasAttribute('data-drawn'),'the actual table observer decorated the model row before focus capture');
const oldDrawn=oldGroup.getAttribute('data-drawn');oldControl.focus();assert.equal(document.activeElement,oldControl);
F.context.focusReport=report(3);
run('keepFocus(document.getElementById("focus-case"),()=>{document.getElementById("focus-case").innerHTML=V.cacheReport(focusReport);})');
const newControl=box.querySelector('[data-cache-row="claude/c"] .read-expand');
assert.equal(oldControl.isConnected,false);assert.notEqual(newControl,oldControl);
assert.ok(document.activeElement===newControl,'a model reading control survives runtime row metadata without naming that metadata in the focus rule');
assert.equal(newControl.textContent,'c');assert.equal(newControl.focusOptions?.preventScroll,true);
await flush();
assert.notEqual(newControl.closest('tr').getAttribute('data-drawn'),oldDrawn,'the new report really changes the model row index');
assert.equal(document.activeElement,newControl,'table adoption leaves the restored model reading control focused');
const deferred=()=>{let resolve,reject;const promise=new Promise((yes,no)=>{resolve=yes;reject=no;});return {promise,resolve,reject};};
// Supply only the public registration/render lifecycle at this test boundary.
const registry=F.context.customElements,whenDefined=registry.whenDefined;
const start=(paint,opts='{}')=>{F.context.focusPaint=paint;return run('keepFocus(document.getElementById("focus-case"),focusPaint,'+opts+')');};
const prepare=(html=waControl)=>{box.innerHTML=html;box.querySelector('wa-button').focus();};
function delayedPaint({html=waControl,shadow=false,selector='wa-button'}={}) {
 const render=deferred();let target,ready=false,calls=0;
 const paint=()=>{
  box.innerHTML=html;target=box.querySelector(selector);target.updateComplete=render.promise;
  if(shadow)target.shadowRoot={activeElement:null};
  target.checkVisibility=()=>{assert.equal(ready,true,'visibility is evaluated only after render');return true;};
  const focus=target.focus.bind(target);
  target.focus=opts=>{assert.equal(ready,true,'public focus requires a rendered inner control');calls++;focus(opts);};
 };
 return {paint,render,get target(){return target;},get calls(){return calls;},finish(){ready=true;render.resolve(true);}};
}
for(const shadow of [false,true]) {
 prepare();const registration=deferred(),next=delayedPaint({shadow});let registered=false,reads=0;
 registry.whenDefined=tag=>{assert.equal(tag,'wa-button');return registration.promise;};
 const result=start(()=>{next.paint();Object.defineProperty(next.target,'updateComplete',{get(){assert.equal(registered,true,'render promise read only after definition');reads++;return next.render.promise;}});});
 assert.equal(box.firstElementChild,next.target,'paint remains synchronous');assert.equal(reads,0);assert.equal(next.calls,0);
 await flush();assert.equal(next.calls,0,'registration is still pending');
 registered=true;registration.resolve();await flush();assert.equal(reads,1);assert.equal(next.calls,0,'a shadow root does not imply its inner control has rendered');
 next.finish();await result;assert.equal(next.calls,1);assert.equal(document.activeElement,next.target);assert.equal(next.target.focusOptions.preventScroll,true);
}
registry.whenDefined=whenDefined;

// Consecutive paints capture the pending identity even while browser focus is body.
prepare();const earlier=delayedPaint(),later=delayedPaint();const oldResult=start(earlier.paint),newResult=start(later.paint);
assert.equal(document.activeElement,document.body);assert.notEqual(earlier.target,later.target);
later.finish();await newResult;earlier.finish();await oldResult;
assert.equal(earlier.calls,0,'superseded render cannot focus');assert.equal(later.calls,1);assert.equal(document.activeElement,later.target);

// Nested paints hand their newer choice to an enclosing paint that replaces it again.
prepare('<section data-group="x">'+waControl+'</section>');
let nestedTarget;const nestedRender=deferred();
F.context.nestedPaint=()=>{
 box.querySelector('section').innerHTML='<wa-button data-new-control="new">new choice</wa-button>';
 nestedTarget=box.querySelector('wa-button');nestedTarget.updateComplete=nestedRender.promise;
};
const final=delayedPaint({html:'<section data-group="x"><wa-button data-new-control="new">new choice</wa-button>'+waControl+'</section>'});
const nestedResult=start(()=>{
 run('keepFocus(document.querySelector("#focus-case section"),nestedPaint,{first:()=>document.querySelector("#focus-case wa-button")})');
 final.paint();
});
final.finish();await nestedResult;nestedRender.resolve();await flush();
assert.equal(document.activeElement,final.target,'outer paint keeps the latest nested identity instead of its old leaf');assert.equal(final.calls,1);assert.equal(nestedTarget.isConnected,false);
prepare('<section data-group="x">'+waControl+'</section>');
F.context.nestedNativePaint=()=>{box.querySelector('section').innerHTML='<button data-new-control="native">native</button>';};
start(()=>{
 run('keepFocus(document.querySelector("#focus-case section"),nestedNativePaint,{first:()=>document.querySelector("#focus-case button")})');
 assert.equal(document.activeElement,box.querySelector('button'),'nested native restore is immediate');
 box.innerHTML='<section data-group="x"><button data-new-control="native">native</button>'+waControl+'</section>';
});
assert.equal(document.activeElement,box.querySelector('button'),'enclosing replacement preserves the newer native identity immediately');

// Two sibling nested paints must both hand their identity to the still-running
// outer paint, whether the previous nested restore is pending WA or completed native.
for(const firstTag of ['wa-button','button']) {
 prepare('<section data-group="x">'+waControl+'</section>');
 const y=`<${firstTag} data-new-control="y">older</${firstTag}>`,z='<wa-button data-new-control="z">latest</wa-button>';
 const innerRenders=[],innerResults=[],superseded=[];
 const final=delayedPaint({html:'<section data-group="x">'+y+z+'</section>',selector:'[data-new-control="z"]'});
 const outer=start(()=>{
  for(const [index,html,key] of [[0,y,'y'],[1,y+z,'z']]) {
   F.context.siblingPaint=()=>{
    box.querySelector('section').innerHTML=html;
    const target=box.querySelector('[data-new-control="'+key+'"]');
    if(target.tagName==='WA-BUTTON') {
     const render=deferred();innerRenders.push(render);target.updateComplete=render.promise;
     const record={calls:0};superseded.push(record);const focus=target.focus.bind(target);
     target.focus=opts=>{record.calls++;focus(opts);};
    }
   };
   innerResults.push(run('keepFocus(document.querySelector("#focus-case section"),siblingPaint,{first:()=>document.querySelector(\'[data-new-control="'+key+'"]\')})'));
   assert.equal(box.querySelector('[data-new-control="'+key+'"]')!==null,true,'nested '+index+' painted synchronously');
  }
  final.paint();
 });
 assert.ok(box.querySelector('[data-new-control="y"]'),'final DOM keeps the stale identity as a discriminating counterexample');
 final.finish();await outer;
 for(const render of innerRenders.reverse())render.resolve();await Promise.all(innerResults);await flush();
 assert.ok(document.activeElement===final.target,firstTag+' sibling nested paints preserve latest z through the final outer replacement');
 assert.equal(final.calls,1);assert.equal(final.target.focusOptions.preventScroll,true);
 assert.equal(superseded.every(record=>record.calls===0),true,'superseded inner WA restorations never focus');
}

const cancellations=[
 ['user moves elsewhere',next=>{alternative.focus();F.dispatch('focusin',{target:alternative});}],
 ['user moves away then returns to body',next=>{alternative.focus();F.dispatch('focusin',{target:alternative});document.body.focus();}],
 ['user leaves document',()=>F.windowHandlers.blur()],
 ['explicit blur',next=>{F.dispatch('focusout',{target:document.body,relatedTarget:null});}],
 ['document hides',()=>{document.hidden=true;F.dispatch('visibilitychange',{});}],
 ['ancestor hides',()=>box.hidden=true],
 ['ancestor becomes inert',()=>box.inert=true],
 ['host disabled',next=>next.target.disabled=true],
 ['ancestor CSS hides',()=>{box.computedStyle={display:'none'};box.setAttribute('class','css-hidden');}],
 ['disabled fieldset',next=>{const fieldset=new Element('fieldset');box.append(fieldset);fieldset.append(next.target);fieldset.disabled=true;}],
 ['unmanaged same-key replacement',()=>box.innerHTML=waControl],
 ['box is removed',()=>box.remove()]
];
for(const [name,change] of cancellations) {
 prepare();const next=delayedPaint(),result=start(next.paint);await flush();change(next);await flush();
 // Becoming usable again must not revive a cancelled intent.
 box.hidden=false;box.inert=false;document.hidden=false;box.computedStyle={};box.removeAttribute('class');next.target.disabled=false;
 if(!box.isConnected)document.body.append(box);
 next.finish();await result;assert.equal(next.calls,0,name+' cancels delayed restore');
}
// Hiding and reopening during either lifecycle wait permanently cancels the
// intent, except a details summary, which never stopped being displayed.
const surfaces=[
 {name:'details body',html:'<details open><summary>summary</summary><div>'+waControl+'</div></details>',hide:()=>box.querySelector('details').open=false,show:()=>box.querySelector('details').open=true,calls:0},
 {name:'details summary',html:'<details open><summary>'+waControl+'</summary><div>body</div></details>',hide:()=>box.querySelector('details').open=false,show:()=>box.querySelector('details').open=true,calls:1},
 {name:'content-visibility ancestor',html:'<div data-focus-surface>'+waControl+'</div>',hide:()=>{const surface=box.querySelector('[data-focus-surface]');surface.computedStyle={contentVisibility:'hidden'};surface.setAttribute('style','content-visibility:hidden');},show:()=>{const surface=box.querySelector('[data-focus-surface]');surface.computedStyle={contentVisibility:'visible'};surface.setAttribute('style','content-visibility:visible');},calls:0}
];
for(const phase of ['registration','render'])for(const surface of surfaces) {
 prepare(surface.html);const definition=deferred(),next=delayedPaint({html:surface.html});
 registry.whenDefined=()=>definition.promise;const result=start(next.paint);
 if(phase==='render'){definition.resolve();await flush();}
 surface.hide();await flush();surface.show();await flush();
 definition.resolve();next.finish();await result;
 assert.equal(next.calls,surface.calls,surface.name+' '+phase+' wait keeps cancellation across reopen');
 assert.ok(document.activeElement===(surface.calls?next.target:document.body),surface.name+' does not require another user focus move');
}
registry.whenDefined=whenDefined;

// Rendered CSS visibility is a separate, post-update decision.
prepare();const invisible=delayedPaint(),invisibleResult=start(invisible.paint);invisible.target.checkVisibility=()=>false;
invisible.finish();await invisibleResult;assert.equal(invisible.calls,0,'CSS-hidden rendered control is not focused');
prepare();const explicit=delayedPaint();start(()=>{explicit.paint();alternative.focus();});explicit.finish();await flush();
assert.equal(explicit.calls,0);assert.equal(document.activeElement,alternative,'focus deliberately set during paint is not overwritten');

// A rejecting lifecycle remains a failure, is sent to the existing error path,
// and cannot revive an older restore or focus a partly rendered host.
const originalFail=run('fail');const errors=[];F.context.focusError=error=>errors.push(error);run('fail=focusError');
for(const phase of ['registration','render']) {
 prepare();const broken=delayedPaint(),definition=deferred(),error=new Error(phase+' failed');
 registry.whenDefined=()=>definition.promise;
 const result=start(broken.paint);
 if(phase==='registration')definition.reject(error);else {definition.resolve();await flush();broken.render.reject(error);}
 await assert.rejects(result,error);assert.equal(errors.at(-1),error,phase+' failure reaches fail');assert.equal(broken.calls,0);
}
registry.whenDefined=whenDefined;F.context.focusOriginalFail=originalFail;run('fail=focusOriginalFail');
prepare();const interrupted=delayedPaint(),interruptedResult=start(interrupted.paint),paintError=new Error('paint failed');
assert.throws(()=>start(()=>{throw paintError;}),paintError);interrupted.finish();await interruptedResult;assert.equal(interrupted.calls,0,'synchronous paint failure cancels pending restoration');
console.log('PASS focus replacement: native/text immediate restore, WA registration/render barriers with/without shadow root, candidate priority, consecutive/nested paints, user focus/leave/hidden/inert/disabled/replacement cancellation and error propagation');
