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
proto.getBoundingClientRect=function(){return {...bounds.call(this),right:900,height:120,width:180};};
window.matchMedia=()=>({matches:true,addEventListener(){}});
const flush=async()=>{for(let i=0;i<12;i++)await new Promise(resolve=>setImmediate(resolve));};
const images=[];let decodeGate=null;
globalThis.createImageBitmap=async blob=>{
 const bytes=new Uint8Array(await blob.arrayBuffer()),image={bytes,width:20,height:10,closed:false,close(){this.closed=true;}};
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
