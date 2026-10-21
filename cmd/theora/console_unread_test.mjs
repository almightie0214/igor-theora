// The shipped design controller on the shared fixture DOM: the list count
// badges and the read request a chat's draw sends (DESIGN §20.9·§20.10).
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {root} from './rows_dom.mjs';
const read=name=>readFile(new URL('console/'+name,import.meta.url),'utf8');
const url=s=>'data:text/javascript;base64,'+Buffer.from(s).toString('base64');
const graph=url(await read('graph.js')),table=url(await read('table.js'));
const views=url((await read('views.js')).replace("'./graph.js'",JSON.stringify(graph)).replace("'./table.js'",JSON.stringify(table)));
const D=await import(url((await read('design.js')).replace("'/static/views.js'",JSON.stringify(views))));
document.body=root;
const flush=async()=>{for(let i=0;i<8;i++)await Promise.resolve();};
const at='2026-10-20T00:00:00Z';
const config={roles:{reviewer:[{provider:'codex',model:'fixture'}]},models:{}};
const chats=()=>[
 {id:7,title:'한 대화',unread_answers:2,unread_errors:1},
 {id:8,title:'다른 대화',unread_answers:3,unread_errors:1},
 {id:9,title:'읽은 대화',unread_answers:0,unread_errors:0},
 {id:10,title:'텔레그램',kind:'telegram',unread_answers:0,unread_errors:0}
];
const turn=(id,unread,fields)=>({id,text:'질문 '+id,delivery:'done',unread,created_at:at,...fields});
const unreadDetail=()=>({chat:{id:7,title:'한 대화'},turns:[
 turn(70,true,{answer:'첫 답'}),
 turn(71,true,{error:'설계자가 답하지 못했습니다.'}),
 turn(72,false,{answer:'읽은 답'})
]});
function chatScreen(options={}) {
 const posts=[],failures=[];
 let detail=options.detail||unreadDetail(),gate=null;
 const api=D.create(async path=>{
  if(path==='/api/design')return {chats:chats()};
  if(path==='/api/settings')return config;
  if(!path.startsWith('/api/design/'))throw Error('unexpected read '+path);
  const value=structuredClone(detail);
  if(gate)await gate;
  return value;
 },async(path,body)=>{posts.push({path,body:structuredClone(body)});return await (options.reply?options.reply(posts.length):{status:200});},()=>{},error=>failures.push(error.message),()=>{},()=>{});
 const shown=async id=>{await api.draw(root,id,'running',()=>globalThis.location.pathname==='/design/'+id);await flush();};
 return {api,posts,failures,shown,setDetail:value=>{detail=value;},hold:promise=>{gate=promise;},release:()=>{gate=null;}};
}
const item=id=>root.querySelector(`a[href="/design/${id}"]`);
const countBadges=node=>node.querySelectorAll('.badge').filter(b=>['badge open','badge blocked'].includes(b.className)).map(b=>b.className+' '+b.textContent);
let release,saved;
const savedRead=new Promise(resolve=>saved=resolve);

globalThis.location.pathname='/design/7';
root.replaceChildren();
const visibleTab=chatScreen();
await visibleTab.shown(7);
// Only chats with unread turns that are not open carry a count badge, and each
// count is named so the color alone never carries the state.
assert.deepEqual(countBadges(item(8)),['badge open 새 답 3','badge blocked 새 오류 1']);
assert.deepEqual(countBadges(item(9)),[]);
assert.deepEqual(countBadges(item(7)),[]);
assert.deepEqual(countBadges(item(10)),[]);
assert.deepEqual(item(10).querySelectorAll('.badge').map(b=>b.textContent),['Telegram']);
assert.deepEqual(visibleTab.posts,[{path:'/design/read',body:{chat:7,turns:[70,71]}}]);
visibleTab.setDetail({chat:{id:7,title:'한 대화'},turns:[turn(70,false,{answer:'첫 답'}),turn(71,false,{error:'실패'})]});
await visibleTab.shown(7);
assert.equal(visibleTab.posts.length,1,'a draw without unread turns read the chat again');
console.log('PASS visible list: 새 답/새 오류 badges on other chats only, one read request {chat,turns} for the open chat, none without unread turns');

root.replaceChildren();document.hidden=true;
const hiddenStart=chatScreen();
await hiddenStart.shown(7);
assert.ok(root.querySelector('.design-layout'),'a hidden tab must still draw its first base');
assert.match(root.textContent,/첫 답/);
assert.equal(hiddenStart.posts.length,0,'a hidden tab stored the chat as read');
document.hidden=false;
await hiddenStart.shown(7);
assert.deepEqual(hiddenStart.posts.map(p=>p.body),[{chat:7,turns:[70,71]}]);
console.log('PASS hidden start: the first base draws the chat but stores nothing; returning to the tab stores one read');

root.replaceChildren();document.hidden=false;
const heldGet=chatScreen();
heldGet.hold(new Promise(resolve=>release=resolve));
const heldDraw=heldGet.api.draw(root,7,'running',()=>globalThis.location.pathname==='/design/7');
await flush();
document.hidden=true;
release();
await heldDraw;await flush();
assert.ok(root.querySelector('.design-layout'),'the held detail GET must still finish its draw');
assert.equal(heldGet.posts.length,0,'a draw that ended in a hidden tab stored a read');
document.hidden=false;
await heldGet.shown(7);
assert.equal(heldGet.posts.length,1,'the chat was not read after the tab became visible');
console.log('PASS hidden during detail GET: the draw completes without a read and the next visible draw stores one');

root.replaceChildren();document.hidden=false;
const moved=chatScreen();
moved.hold(new Promise(resolve=>release=resolve));
const movedDraw=moved.api.draw(root,7,'running',()=>globalThis.location.pathname==='/design/7');
await flush();
globalThis.location.pathname='/design/8';
release();await movedDraw;await flush();
assert.equal(moved.posts.length,0,'a chat the person left was stored as read');
globalThis.location.pathname='/design/7';
console.log('PASS address change: a detail GET that finishes for another address stores no read');

root.replaceChildren();
const failing=chatScreen({reply:n=>n===1?{status:500,error:'읽음 저장 실패'}:{status:200,read:2}});
await failing.shown(7);
assert.deepEqual(failing.failures,[],'a failed read request raised the error callback');
assert.equal(failing.posts.length,1);
await failing.shown(7);
assert.equal(failing.posts.length,2,'a failed read request was not retried on the next draw');
console.log('PASS failed read: a 500 keeps the badges, raises no error callback and the next draw asks again');
root.replaceChildren();
const inFlight=chatScreen({reply:n=>n===1?savedRead:Promise.resolve({status:200})});
await inFlight.shown(7);
await inFlight.shown(7);
assert.equal(inFlight.posts.length,1,'the same in-flight read was sent again');
saved({status:200});
await flush();
assert.equal(inFlight.posts.length,1);
console.log('PASS in-flight read: a second draw of the same unread turns waits instead of sending again');
console.log(`Environment ${process.version} ${process.platform}/${process.arch}; shipped design.js with the shared fixture DOM, no layout or style checks`);
