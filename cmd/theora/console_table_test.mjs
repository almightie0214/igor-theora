// Shipped modules, real HTTP APIs, Chromium DOM/layout; no DOM imitation.
// A fixed-size iframe gives the app an exact viewport on every window system.
// The test script is added by an HTTP proxy; production modules/CSS stay intact.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {spawn} from 'node:child_process';
import {createServer,request} from 'node:http';
import {join} from 'node:path';
const read=name=>readFile(new URL('console/'+name,import.meta.url),'utf8');
const moduleURL=text=>'data:text/javascript;base64,'+Buffer.from(text).toString('base64');
const tableURL=moduleURL(await read('table.js'));
const T=await import(tableURL);
const V=await import(moduleURL((await read('views.js')).replace("'./table.js'",JSON.stringify(tableURL)).replace("'./graph.js'",JSON.stringify(moduleURL(await read('graph.js'))))));
const expected={board:['goal','id','title','status','attempt','touches','updated'],goals:['id','title','status'],done:['goal','id','title','attempt','commit','completed']};
const task={project:'A',goal:'g',id:'t',seq:4,goal_seq:3,title:'Full <title> & text',goal_title:'Full Goal title',status:'done',attempt:0,touches:[],merged_commit:'0123456789abcdef',updated_at:'2026-10-15T12:00:00Z'};
const ids=markup=>[...markup.matchAll(/<td data-col="([^"]+)"/g)].map(m=>m[1]);
for(const [screen,keys] of Object.entries(expected)) {
 assert.deepEqual(T.screens[screen],keys);assert.equal(T.columnCount(screen),keys.length);
 const frame=screen==='board'?V.boardTable():screen==='goals'?V.goalBoardTable():V.doneTable({rows:[task],page:1,total:1});
 assert.equal((frame.match(/<table[ >]/g)||[]).length,1);
 assert.deepEqual([...frame.matchAll(/<th scope="col" data-col="([^"]+)"/g)].map(m=>m[1]),keys);
 for(const key of keys)assert.ok(frame.includes(`<col data-col="${key}"${key==='title'?'':` width="${T.columns[key].width}"`}>`));
 assert.ok(frame.includes(`<table width="${keys.reduce((n,key)=>n+T.columns[key].width,0)}"`));
 assert.ok(frame.includes('class="table-scroll" tabindex="0"'));
}
assert.equal(T.columns.goal.width,320);
assert.deepEqual(ids(V.taskRow(task,[task])),expected.board);
assert.deepEqual(ids(V.goalTaskRow(task,[task])),expected.goals);
assert.deepEqual(ids(V.doneTable({rows:[task],page:1,total:1})),expected.done);
assert.match(V.taskRow(task,[task]),/Full &lt;title&gt; &amp; text/);
for(const folded of [true,false]) {
 assert.match(V.groupRow('pending',2,folded,T.columnCount('board')),/colspan="7"/);
 assert.ok(V.groupRow('pending',2,folded,7).includes(`aria-expanded="${!folded}"`));
 const g={project:'A',id:'g',seq:3,title:'Goal',done:0,total:2,status:'open'};
 for(const row of [V.goalGroup(g,folded),V.finishedGoals(1,folded)]) {
  assert.match(row,/colspan="3"/);assert.ok(row.includes(`aria-expanded="${!folded}"`));
 }
}
assert.doesNotMatch(V.doneTable({rows:[],page:1,total:0}),/<table/);
assert.match(V.doneTable({rows:[],page:1,total:0}),/0–0 \/ 0/);
console.log('Column contracts: board 7 / Goal 3 / done 6; Goal 320px; row IDs, widths, colspan, folds, escaping, empty page OK');

let receiveDOM;
async function browserDOM(profile,width,url) {
 const args=['--headless','--disable-gpu','--no-sandbox','--no-first-run','--no-default-browser-check','--disable-background-networking','--disable-sync','--force-device-scale-factor=1','--window-size=1600,1100','--user-data-dir='+join(profile,String(width)),url];
 for(const name of ['chromium','chromium-browser','google-chrome','chrome','msedge','C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe','C:/Program Files/Google/Chrome/Application/chrome.exe']) {
  const child=spawn(name,args,{stdio:['ignore','pipe','pipe']});
  const result=await new Promise((resolve,reject)=>{
   let err='';const timer=setTimeout(()=>{child.kill();reject(new Error('Browser timeout: '+err));},40000);
   child.stderr.on('data',data=>err+=data);
   receiveDOM=value=>{clearTimeout(timer);resolve(value);child.kill();};
   child.once('error',error=>{clearTimeout(timer);error.code==='ENOENT'?resolve(null):reject(error);});
   child.once('close',code=>{clearTimeout(timer);reject(new Error('Browser exited before DOM result '+code+': '+err));});
  });
  if(!result)continue;
  assert.equal(result.status,'pass',result.error);
  assert.equal(result.viewport,width,'wrong tested viewport');
  console.log('Actual DOM PASS',name,JSON.stringify(result));return;
 }
 throw new Error('Actual DOM check requires a Chromium browser; none found');
}
// This function runs inside the browser against the actual console controller.
async function checkDOM(width) {
 const $=s=>document.querySelector(s);
 const check=(value,message)=>{if(!value)throw new Error(message);};
 const wait=async predicate=>{for(let n=0;n<300;n++){if(predicate())return;await new Promise(r=>setTimeout(r,20));}throw new Error('DOM wait timed out: '+predicate);};
 const visible=el=>el&&getComputedStyle(el).display!=='none'&&el.getBoundingClientRect().width>0;
 const metrics=[];
 let requests=0,pending=0;const original=window.fetch;
 window.fetch=async(...args)=>{requests++;pending++;try{return await original(...args);}finally{pending--;}};
 async function unchanged(node,selector) {
  const before=requests;await fetch('/table-change');
  await wait(()=>requests>before+1&&pending===0);
  await new Promise(r=>setTimeout(r,100));
  check($(selector)===node,'unchanged refresh replaced '+selector);
 }
 function columns(table,ids) {
  const head=[...table.querySelectorAll('th')];
  check(head.map(x=>x.dataset.col).join(',')===ids.join(','),'screen columns differ');
  for(const key of ids){check(visible(table.querySelector('th[data-col="'+key+'"]')),'hidden header '+key);check(visible(table.querySelector('tr[data-task] td[data-col="'+key+'"]')),'hidden cell '+key);}
  for(const cell of table.querySelectorAll('tr.group td'))check(cell.colSpan===ids.length,'group colspan differs');
  const goal=table.querySelector('th[data-col="goal"]');
  if(goal)check(Math.round(goal.getBoundingClientRect().width)===320,'Goal width changed');
  check(table.querySelector('th[data-col="title"]').getBoundingClientRect().width>=320,'title below default minimum');
 }
 function scroll(table,label) {
  const wrap=table.closest('.table-scroll');
  check(wrap.scrollWidth>wrap.clientWidth,label+' must overflow at '+width);
  wrap.scrollLeft=wrap.scrollWidth;check(wrap.scrollLeft>0,label+' cannot scroll');
  const last=table.querySelector('tr[data-task] td:last-child').getBoundingClientRect(),box=wrap.getBoundingClientRect();
  check(last.right<=box.right+1&&last.right>box.left,label+' last column unreachable');
  metrics.push({screen:label,viewport:width,client:wrap.clientWidth,scrollWidth:wrap.scrollWidth,left:wrap.scrollLeft});
 }
 await wait(()=>$('#board tr[data-task]'));
 let table=$('#board'),row=table.querySelector('tr[data-task]');
 columns(table,['goal','id','title','status','attempt','touches','updated']);
 check(Math.round(table.querySelector('th[data-col="goal"]').getBoundingClientRect().width)===320,'Goal default width not 320px');
 const title=row.querySelector('.full-title');title.focus();
 check(document.activeElement===title&&getComputedStyle(title).whiteSpace==='normal'&&title.scrollHeight===title.clientHeight,'keyboard cannot read full Goal title');
 title.blur();title.dispatchEvent(new MouseEvent('mouseover',{bubbles:true}));
 check(title.title.length>=40,'hover title absent');
 await unchanged(row,'#board tr[data-task]');
 const group=row.previousElementSibling;
 const button=group.querySelector('[data-group]');button.focus();button.click();
 check(row.hidden&&group.querySelector('[data-group]').getAttribute('aria-expanded')==='false','status fold failed');
 check(document.activeElement===group.querySelector('[data-group]'),'fold lost status group focus');
 await unchanged(row,'#board tr[data-task]');check(row.hidden,'refresh lost folded group');
 group.querySelector('[data-group]').click();check(!row.hidden,'status unfold failed');
 row.focus();await unchanged(row,'#board tr[data-task]');check(document.activeElement===row,'status refresh lost focus');
 if(width<1400)scroll(table,'status');
 row.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true}));
 await wait(()=>!$('#detail').hidden&&$('#detail-facts h2'));
 columns(table,['goal','id','title','status','attempt','touches','updated']);
 check(row.classList.contains('selected'),'status selection absent');
 if(width>=900)scroll(table,'status detail open');
 $('#expand').click();check($('#detail').classList.contains('expanded'),'status detail did not expand');
 $('#expand').click();$('#close-detail').click();
 check($('#detail').hidden&&$('#board')===table,'status close lost table');
 $('[data-board-view="goals"]').click();await wait(()=>$('#goal-board tr[data-task]'));
 table=$('#goal-board');columns(table,['id','title','status']);
 const goalButton=table.querySelector('[data-goal-group]');goalButton.focus();
 await unchanged(table.querySelector('tbody'),'#goal-board tbody');check(document.activeElement===goalButton,'Goal refresh lost focus');
 goalButton.click();check(!$('#goal-board tr[data-task]'),'Goal fold failed');
 $('#goal-board [data-goal-group]').click();await wait(()=>$('#goal-board tr[data-task]'));
 const finished=$('[data-goal-group="@finished"]');check(finished?.getAttribute('aria-expanded')==='false','finished Goals not folded');
 finished.click();await wait(()=>$('[data-goal-group$="/closed"]'));
 check($('[data-goal-group$="/closed"]').getAttribute('aria-expanded')==='false','closed Goal not folded');
 $('[data-goal-group$="/closed"]').click();await wait(()=>[...document.querySelectorAll('#goal-board tr[data-task]')].some(el=>el.dataset.task.endsWith('/closed/c')));
 if(width===390)scroll(table,'goals');
 $('#sidebar a[href="/done"]').click();await wait(()=>$('.done-table tr[data-task]'));
 table=$('.done-table');row=table.querySelector('tr[data-task]');
 const keys=['goal','id','title','attempt','commit','completed'];columns(table,keys);
 row.focus();await unchanged(row,'.done-table tr[data-task]');check(document.activeElement===row,'done refresh lost focus');
 const wrap=table.closest('.table-scroll');if(width<1400)scroll(table,'done closed');
 const left=wrap.scrollLeft;row.click();await wait(()=>!$('#detail').hidden&&$('#detail-facts h2'));
 check(row.classList.contains('selected'),'selection lost');columns(table,keys);
 if(width>=900)scroll(table,'done detail open');
 $('#expand').click();check($('#detail').classList.contains('expanded'),'detail did not expand');
 // Expanded/phone detail intentionally occupies the viewport; columns remain
 // in the same DOM and become reachable again on restore/close.
 for(const key of keys)check(getComputedStyle(table.querySelector('td[data-col="'+key+'"]').parentElement).display!=='none','column removed while expanded');
 $('#expand').click();check(!$('#detail').classList.contains('expanded'),'detail did not restore');
 $('#close-detail').click();check($('#detail').hidden,'detail did not close');
 check($('.done-table')===table&&table.querySelector('tr[data-task]')===row,'detail replaced table');
 columns(table,keys);if(width<1400)scroll(table,'done after close');
 check(wrap.scrollLeft>=left,'detail lost horizontal scroll');
 return metrics;
}
if(process.argv[2]) {
 const origin=new URL(process.argv[2]);let width=1440;
 const proxy=createServer((req,res)=>{
  if(req.url==='/table-host') {
   res.setHeader('Content-Type','text/html');
   res.end(`<iframe title="Console test viewport" width="${width}" height="900" frameborder="0" src="/tasks"></iframe>`);return;
  }
  if(req.url==='/table-result') {
   let body='';req.on('data',data=>body+=data);req.on('end',()=>{res.end('OK');receiveDOM(JSON.parse(body));});return;
  }
  if(req.url==='/table-check.js') {
   res.setHeader('Content-Type','text/javascript');
   res.end(`let result;try{const metrics=await (${checkDOM})(${width});result={status:'pass',browser:navigator.userAgent,viewport:innerWidth,metrics};}catch(error){result={status:'fail',error:error.stack};}await fetch('/table-result',{method:'POST',body:JSON.stringify(result)});`);return;
  }
  const upstream=request(new URL(req.url,origin),{method:req.method,headers:{...req.headers,host:origin.host}},response=>{
   res.writeHead(response.statusCode,response.headers);
   if(response.headers['content-type']?.startsWith('text/html')) {
    let html='';response.on('data',data=>html+=data);response.on('end',()=>res.end(html.replace('</body>','<script type="module" src="/table-check.js"></script></body>')));
   } else response.pipe(res);
  });
  upstream.on('error',error=>{res.destroy(error);});res.on('close',()=>upstream.destroy());req.pipe(upstream);
 });
 await new Promise(resolve=>proxy.listen(0,'127.0.0.1',resolve));
 console.log('DOM environment:',process.platform,process.version,'temporary store; ephemeral HTTP/SSE proxy; isolated browser profile');
 try {
  for(width of [1440,1024,390])await browserDOM(process.argv[3],width,`http://127.0.0.1:${proxy.address().port}/table-host`);
 } finally {proxy.closeAllConnections();await new Promise(resolve=>proxy.close(resolve));}
}
