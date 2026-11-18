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
console.log('PASS focus replacement: automatic data keys, unkeyed ordinal, changing tooltip, real decorated cache report, missing group/control/ancestors, disabled controls, first, alternatives, outside focus and no candidate');
