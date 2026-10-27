import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {test} from 'node:test';
import {root} from './rows_dom.mjs';

const read=name=>readFile(new URL('console/'+name,import.meta.url),'utf8');
const url=s=>'data:text/javascript;base64,'+Buffer.from(s).toString('base64');
const graph=url(await read('graph.js')),table=url(await read('table.js'));
const views=url((await read('views.js')).replace("'./graph.js'",JSON.stringify(graph)).replace("'./table.js'",JSON.stringify(table)));
const D=await import(url((await read('design.js')).replace("'/static/views.js'",JSON.stringify(views))));
document.body=root;
const proto=Object.getPrototypeOf(document.createElement('div'));
proto.hasAttribute=function(name){return this.getAttribute(name)!==undefined;};
window.addEventListener=()=>{};
const bounds=proto.getBoundingClientRect;
let stageWidth=200,stageHeight=120;
const width=Object.getOwnPropertyDescriptor(proto,'clientWidth').get,height=Object.getOwnPropertyDescriptor(proto,'clientHeight').get;
Object.defineProperty(proto,'clientWidth',{get(){return this.classList.contains('photo-image')?stageWidth:width.call(this);}});
Object.defineProperty(proto,'clientHeight',{get(){return this.classList.contains('photo-image')?stageHeight:height.call(this);}});
proto.getBoundingClientRect=function(){if(this.classList.contains('photo-image'))return {left:0,top:0,right:stageWidth,bottom:stageHeight,width:stageWidth,height:stageHeight};return {...bounds.call(this),right:900,height:120,width:180};};
window.matchMedia=()=>({matches:true,addEventListener(){}});
const flush=async()=>{for(let i=0;i<12;i++)await new Promise(resolve=>setImmediate(resolve));};
const images=[];let decodeGate=null;
globalThis.createImageBitmap=async blob=>{
 const bytes=new Uint8Array(await blob.arrayBuffer()),image={bytes,width:400,height:200,closed:false,close(){this.closed=true;}};
 images.push(image);if(decodeGate)await decodeGate;return image;
};
const config={assistant:{name:'',mode:'sandbox',folders:[],rules:[]},roles:{reviewer:[{provider:'codex',model:'model',effort:'high'}]},models:{},models_shown:[]};
const photo=(id,name)=>({id,name,mime:'image/png',size:12});
const note={id:9,name:'note.txt',mime:'text/plain',size:5};
const room={chat:{id:7,title:'사진'},drafts:[],turns:[
 {id:1,text:'첫 글',answer:'답',delivery:'done',attachments:[photo(11,'first.png'),note,photo(12,'second.png')]},
 {id:2,text:'질문',answer:'답',delivery:'done',decision:{questions:[{title:'선택',options:[]}]}},
 {id:3,kind:'answer',source_turn_id:2,text:'선택: 답',delivery:'done',attachments:[photo(13,'choice.png')]},
 {id:4,text:'취소',delivery:'cancelled',attachments:[photo(14,'cancel.png')]},
 {id:5,text:'대기',delivery:'queued',edit_version:1,attachments:[note,photo(15,'queue.png')]},
 {id:6,text:'진행',delivery:'running',run_id:700}
]};
const calls=[],writes=[],held=new Map();let current=room;
let controller;
const render=(id=7,source='A')=>controller.draw(root,id,'running',()=>true,{source});
controller=D.create(async(path,type)=>{
 calls.push({path,type});
 if(path==='/api/design')return {chats:[{...current.chat,project:'A'}]};
 if(path==='/api/settings')return config;
 if(path.startsWith('/api/design/attachment/')) {
  if(held.has(path))return held.get(path);
  if(path.includes('/12?'))throw Error('이미지 읽기 실패');
  return new Uint8Array([Number(path.match(/attachment\/(\d+)/)[1])]).buffer;
 }
 if(path.startsWith('/api/log/'))return [];
 return structuredClone(current);
},async(path,body)=>{writes.push({path,body});return {status:200};},async()=>{},error=>{throw error;},()=>render(),()=>{});
const dialog=()=>root.querySelector('dialog.design-photo-viewer');
const button=id=>root.querySelector(`button[data-photo-id="${id}"]`);
const name=()=>dialog().querySelector('.photo-name').textContent;
const count=()=>dialog().querySelector('.photo-count').textContent;
const activate=(node,key)=>{const event={type:'keydown',key,bubbles:true,target:node,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};node.dispatchEvent(event);if(!event.defaultPrevented)node.click();};
const key=(node,value)=>{const event={type:'keydown',key:value,bubbles:true,target:node,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};node.dispatchEvent(event);};

test('sent photos keep their conversation, sequence, reading place and input',async()=>{
 await render();await flush();
 const thread=document.getElementById('design-thread'),input=document.getElementById('design-text');
 thread.scrollTop=45;thread.fire('scroll');const place=thread.scrollTop;
 input.value='작성 중';input.selectionStart=1;input.selectionEnd=3;
 assert.equal(root.querySelector('[data-message="1:user"]').querySelector('a').getAttribute('href'),'/api/design/attachment/9?project=A');
 assert.equal(root.querySelectorAll('button[data-photo-id="13"]').length,1,'답한 카드의 사진은 한 번만 표시');
 const opener=button(11);opener.focus();opener.click();await flush();
 assert.ok(dialog()?.open);assert.equal(name(),'first.png');assert.match(count(),/1\s*\/\s*4/);
 assert.deepEqual([...dialog().querySelector('canvas').drawn.bytes],[11],'검증된 첨부 바이트를 canvas에 그린다');
 assert.equal(dialog().querySelector('.photo-prev').disabled,true);
 assert.equal(calls.at(-1).path,'/api/design/attachment/11?project=A');
 key(dialog(),'ArrowRight');await flush();assert.equal(name(),'second.png');
 assert.ok(dialog().querySelector('.photo-status').textContent,'실패를 창 안에서 알린다');
 dialog().querySelector('.photo-next').click();await flush();assert.equal(name(),'choice.png');
 dialog().querySelector('.photo-next').click();await flush();assert.equal(name(),'queue.png');
 assert.equal(dialog().querySelector('.photo-next').disabled,true);assert.match(count(),/4\s*\/\s*4/);
 key(dialog(),'ArrowLeft');await flush();assert.equal(name(),'choice.png');
 const stream=EventSource.all.at(-1);assert.ok(stream);
 stream.emit('update',1,{turn:6,run:700,events:[{seq:1,request:1,attempt:1,kind:'reply',item:0,op:'begin',text:'실시간 답'}]});
 assert.match(root.querySelector('[data-message="6:answer"]').textContent,/실시간 답/);assert.equal(name(),'choice.png');
 room.turns[0].answer='새 답';room.turns.push({id:7,text:'새 사진',delivery:'done',attachments:[photo(16,'new.png')]});
 await render();await flush();assert.ok(dialog().open);assert.equal(name(),'choice.png');assert.match(count(),/3\s*\/\s*4/);
 dialog().querySelector('.photo-close').click();await flush();
 assert.equal(dialog()?.open||false,false);assert.equal(document.activeElement,button(11));assert.equal(thread.scrollTop,place);
 assert.equal(input.value,'작성 중');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);assert.deepEqual(writes,[]);
 activate(button(16),'Enter');await flush();assert.ok(dialog().open);assert.equal(name(),'new.png');assert.match(count(),/5\s*\/\s*5/);
 const conversation=root.querySelector('.design-conversation');
 key(conversation,'Escape');key(conversation,'Escape');await flush();
 assert.ok(dialog().open);assert.equal(document.getElementById('design-stop-status').textContent,'');assert.deepEqual(writes,[]);
 key(dialog(),'Escape');await flush();assert.equal(dialog()?.open||false,false);assert.deepEqual(writes,[]);
 const queue=root.querySelector('[data-queue-bubble="5"]');assert.equal(queue.getAttribute('aria-expanded'),'false');
 queue.querySelector('a').click();assert.equal(queue.getAttribute('aria-expanded'),'false','첨부 링크가 대기 동작을 펼치면 안 된다');
 button(15).click();await flush();assert.equal(name(),'queue.png');assert.equal(queue.getAttribute('aria-expanded'),'false','사진 보기가 대기 동작을 펼치면 안 된다');
 dialog().querySelector('.photo-close').click();await flush();
});

test('late reads cannot paint another selection or conversation',async()=>{
 let release;const wait=new Promise(resolve=>{release=resolve;});held.set('/api/design/attachment/11?project=A',wait);
 button(11).click();await flush();assert.ok(dialog().open);
 assert.ok(dialog().querySelector('.photo-status').textContent,'읽는 동안 상태를 알린다');assert.equal(dialog().querySelector('canvas').hidden,true);
 dialog().querySelector('.photo-next').click();await flush();assert.equal(name(),'second.png');
 release(new Uint8Array([11]).buffer);await flush();assert.equal(name(),'second.png');assert.ok(dialog().querySelector('.photo-status').textContent);
 held.delete('/api/design/attachment/11?project=A');
 current={chat:{id:7,title:'다른 출처'},drafts:[],turns:[{id:9,text:'다른 사진',delivery:'done',attachments:[photo(11,'other.png')]}]};
 await render(7,'B');await flush();assert.equal(dialog()?.open||false,false);
 activate(button(11),'Enter');await flush();assert.equal(name(),'other.png');assert.match(count(),/1\s*\/\s*1/);
 assert.equal(dialog().querySelector('.photo-prev').hidden,true);assert.equal(dialog().querySelector('.photo-next').hidden,true);
 assert.equal(calls.at(-1).path,'/api/design/attachment/11?project=B');
 dialog().querySelector('.photo-close').click();
 let finish;const delayed=new Promise(resolve=>{finish=resolve;});held.set('/api/design/attachment/11?project=B',delayed);
 button(11).click();await flush();const old=dialog();assert.ok(old.open);
 current={chat:{id:8,title:'다른 대화'},drafts:[],turns:[]};await render(8,'B');await flush();assert.equal(dialog()?.open||false,false);
 finish(new Uint8Array([11]).buffer);await flush();assert.equal(old.isConnected,false);assert.equal(old.querySelector('canvas').drawn,undefined);
 held.delete('/api/design/attachment/11?project=B');
 current={chat:{id:7,title:'다른 출처'},drafts:[],turns:[{id:9,text:'사진',delivery:'done',attachments:[photo(11,'other.png')]}]};
 await render(7,'B');await flush();let decodeDone;decodeGate=new Promise(resolve=>{decodeDone=resolve;});
 button(11).click();await flush();const image=images.at(-1);assert.equal(image.closed,false);
 root.replaceChildren();for(const observer of MutationObserver.all)observer.check();await flush();assert.equal(dialog()?.open||false,false);
 decodeDone();decodeGate=null;await flush();assert.equal(image.closed,true,'화면 이탈 뒤 늦은 디코딩 자원을 닫는다');
});

const stage=()=>dialog().querySelector('.photo-image');
const canvas=()=>dialog().querySelector('canvas');
const rect=()=>{const [x,y,w,h]=canvas().drawArgs;return {x,y,w,h};};
const near=(a,b)=>assert.ok(Math.abs(a-b)<0.01,`${a} != ${b}`);
const event=(node,type,values={})=>{const e={type,bubbles:true,...values,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};node.dispatchEvent(e);return e;};
const point=(type,id,x,y)=>event(stage(),type,{pointerId:id,pointerType:'touch',button:0,clientX:x,clientY:y});
const resize=()=>{for(const observer of ResizeObserver.all)observer.check(stage());};

test('zoom, pan, pinch and resizing keep the photo and conversation',async()=>{
 current={chat:{id:7,title:'사진'},drafts:[],turns:[{id:1,text:'사진',answer:'답',delivery:'done',attachments:[photo(11,'first.png'),photo(13,'next.png')]},{id:2,text:'이전 글',answer:'답',delivery:'done'},{id:3,text:'다음 글',answer:'답',delivery:'done'}]};
 await render(7,'A');await flush();
 const input=document.getElementById('design-text'),thread=document.getElementById('design-thread');
 input.value='작성 중';input.selectionStart=1;input.selectionEnd=3;thread.scrollTop=45;thread.fire('scroll');const place=thread.scrollTop;
 button(11).click();await flush();const fit=rect();assert.deepEqual([...canvas().drawn.bytes],[11]);
 const wheel=event(stage(),'wheel',{deltaY:-100,clientX:60,clientY:60});assert.equal(wheel.defaultPrevented,true);
 const enlarged=rect();assert.ok(enlarged.w>fit.w);near((60-fit.x)/fit.w,(60-enlarged.x)/enlarged.w);
 dialog().querySelector('.photo-zoom-out').click();assert.ok(rect().w<enlarged.w);
 dialog().querySelector('.photo-zoom-in').click();assert.ok(rect().w>fit.w);
 const beforeKey=rect();key(dialog(),'+');assert.ok(rect().w>beforeKey.w);key(dialog(),'-');assert.ok(rect().w<beforeKey.w*1.01);
 point('pointerdown',1,100,60);point('pointermove',1,10000,60);const right=rect();assert.ok(right.x<=0&&right.x+right.w>=stageWidth);
 point('pointermove',1,-10000,60);const left=rect();assert.ok(left.x<=0&&left.x+left.w>=stageWidth);assert.ok(left.x<right.x);
 point('pointerup',1,-10000,60);
 dialog().querySelector('.photo-fit').click();near(rect().w,fit.w);near(rect().x,fit.x);
 point('pointerdown',1,60,60);point('pointerdown',2,140,60);point('pointermove',2,180,60);const pinch=rect();assert.ok(pinch.w>fit.w);
 point('pointerup',2,180,60);const beforePan=rect();point('pointermove',1,80,60);assert.notEqual(rect().x,beforePan.x,'남은 한 손가락은 새 기준으로 이동');
 point('pointercancel',1,80,60);const cancelled=rect();point('pointermove',1,20,60);assert.deepEqual(rect(),cancelled);
 point('pointerdown',3,100,60);stage().releasePointerCapture(3);point('lostpointercapture',3,100,60);point('pointermove',3,20,60);assert.deepEqual(rect(),cancelled);
 await render(7,'A');await flush();assert.equal(name(),'first.png');assert.deepEqual(rect(),cancelled,'같은 대화 갱신은 확대와 이동을 유지');
 const center=(stageWidth/2-cancelled.x)/cancelled.w,relative=cancelled.w/fit.w;
 stageWidth=300;stageHeight=180;resize();const resized=rect();near(resized.w/stageWidth,relative);near((stageWidth/2-resized.x)/resized.w,center);
 dialog().querySelector('.photo-next').click();await flush();assert.equal(name(),'next.png');assert.deepEqual([...canvas().drawn.bytes],[13]);near(rect().w,stageWidth);
 stageWidth=200;stageHeight=120;resize();near(rect().w,stageWidth);
 for(let i=0;i<3;i++)dialog().querySelector('.photo-zoom-in').click();
 point('pointerdown',1,100,60);point('pointermove',1,10000,60);point('pointermove',1,9990,60);point('pointerup',1,9990,60);
 point('pointerdown',1,10,60);point('pointerdown',2,70,60);
 const edge=rect(),anchor=(40-edge.x)/edge.w;
 point('pointermove',2,50,60);near((30-rect().x)/rect().w,anchor);
 point('pointerup',2,50,60);point('pointerup',1,10,60);
 dialog().querySelector('.photo-close').click();assert.equal(input.value,'작성 중');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);assert.equal(thread.scrollTop,place);assert.deepEqual(writes,[]);
 stageWidth=200;stageHeight=120;
});

test('fullscreen distinguishes browser exit, rejection and late completion',async()=>{
 await render(7,'A');await flush();button(11).click();await flush();let view=dialog();
 const full=()=>view.querySelector('.photo-full');
 full().click();await flush();assert.ok(view.open);assert.equal(full().getAttribute('aria-pressed'),'true');assert.equal(view.querySelector('.photo-full-status').textContent,'브라우저 전체화면을 사용할 수 없어 앱 화면 전체로 표시합니다','미지원 안내');
 full().click();await flush();
 let deny=false,delay=false,finish;
 proto.requestFullscreen=function(){
  if(this.tagName==='dialog'||!this.isConnected)return Promise.reject(new TypeError('invalid fullscreen element'));
  if(deny)return Promise.reject(Error('denied'));
  const element=this,complete=()=>{document.fullscreenElement=element;document.dispatchEvent({type:'fullscreenchange'});};
  if(delay)return new Promise(resolve=>{finish=()=>{complete();resolve();};});
  complete();return Promise.resolve();
 };
 document.exitFullscreen=async()=>{document.fullscreenElement=null;document.dispatchEvent({type:'fullscreenchange'});};
 await assert.rejects(view.requestFullscreen(),TypeError);
 let surface=view.querySelector('.photo-surface');assert.ok(surface?.isConnected);
 full().click();await flush();assert.equal(document.fullscreenElement,surface);assert.equal(full().getAttribute('aria-pressed'),'true');
 key(view,'Escape');assert.ok(view.open,'native 전체화면에서 Esc는 뷰어를 닫지 않는다');
 await document.exitFullscreen();assert.ok(view.open,'브라우저가 전체화면만 종료하면 뷰어는 유지');assert.equal(full().getAttribute('aria-pressed'),'false');
 deny=true;full().click();await flush();assert.ok(view.open);assert.equal(full().getAttribute('aria-pressed'),'true');assert.equal(view.querySelector('.photo-full-status').textContent,'브라우저 전체화면을 사용할 수 없어 앱 화면 전체로 표시합니다','거부 안내');
 full().click();await flush();deny=false;
 full().click();await flush();assert.equal(document.fullscreenElement,surface);view.querySelector('.photo-close').click();await flush();assert.equal(document.fullscreenElement,null);assert.equal(view.open,false);
 button(11).click();await flush();view=dialog();surface=view.querySelector('.photo-surface');assert.ok(surface?.isConnected);
 delay=true;full().click();view.querySelector('.photo-close').click();finish();await flush();assert.equal(document.fullscreenElement,null,'닫힌 뒤 완료된 전체화면도 정리');assert.equal(view.open,false);assert.deepEqual(writes,[]);
 delete proto.requestFullscreen;delete document.exitFullscreen;
});
