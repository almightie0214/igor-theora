Object.assign(state,{navigation:0,project:'',source:'',query:'',projects:[],browse:null,taskRef:'',projectDetail:'',doneView:'goals',doneOpen:new Set(),graphCache:new Map(),graphPick:null,pageFocus:null});
let route, routeTask, home, screen;
let detailOpener=null, detailReturn=null, detailHome='', detailGoal='';
let projectEntry=false, projectOpener=null;
let listPlace=null;
const runHeads=new Set();
const runHeadWatch=typeof ResizeObserver==='function'?new ResizeObserver(entries=>{
 for(const entry of entries||[])measureRunHead(entry?.target);
 pruneRunHeads();
}):null;
const projectRow=id=>[...document.querySelectorAll('#content [data-project]')].find(button=>button.dataset.project===id)||null;
// Each scroll box keeps its own identity, so a vanished Goal cannot hand its reading position to a surviving box (§18.4).
function scrollBoxKey(node,index) {
 return node.dataset?.graphScroll ? 'graph:'+node.dataset.graphScroll
  : node.querySelector?.('[data-table]')?.dataset.tableKey ? 'table:'+node.querySelector('[data-table]').dataset.tableKey
  : 'box:'+index;
}
function scrollBoxes() {return [...document.querySelectorAll('#content .table-scroll,#content [data-graph-scroll]')];}
function captureListPlace(href=location.href) {
 const path=new URL(href).pathname;
 if(!screenByName(screen)?.list || path.startsWith('/task/') || path.startsWith('/compare/report/'))return;
 const wrap=$('content-wrap');
 listPlace={address:href,wrap:wrap?.scrollTop||0,
  boxes:scrollBoxes().map((node,index)=>[scrollBoxKey(node,index),node.scrollLeft||0,node.scrollTop||0])};
}
function restoreListPlace() {
 const place=listPlace;
 if(!place || place.address!==location.href)return;
 listPlace=null;
 const wrap=$('content-wrap');if(wrap)wrap.scrollTop=place.wrap;
 const nodes=scrollBoxes(), byKey=new Map(nodes.map((node,index)=>[scrollBoxKey(node,index),node]));
 for(const [key,left,top] of place.boxes){const node=byKey.get(key);if(node){node.scrollLeft=left;node.scrollTop=top;}}
}
let addressKey=location.href, detailAddress='', readID=0, retiredReads=[];
const liveReads=new Map();
function address(path,mode='push') {
 if(screen==='decisions')captureDecisionListPlace();
 if(path!==undefined)history[mode==='push'?'pushState':'replaceState'](null,'',path);
 if(addressKey===location.href)return;
 captureListPlace(addressKey);
 if(screen==='usage')captureUsagePlace(addressKey);
 cancelMouseGesture();
 cancelPullRefresh();
 const previous=addressKey;addressKey=location.href;
 const cancelled=[...liveReads.values()].filter(read=>read.address===previous);
 retiredReads=cancelled.map(read=>{read.controller.abort();return read.promise;});
 if(state.refreshRequest && cancelled.length)state.refreshAgain=true;
 routeTask=location.pathname.startsWith('/task/')?location.pathname.slice('/task/'.length):'';
 clearAreaError();
}
const currentProject=()=>state.projects.find(p=>p.current)?.id||'';
const taskParts=key=>{const parts=key.split('/');return parts.length===3?parts:[currentProject(),...parts];};
const sourcePath=(path,source)=>path+(path.includes('?')?'&':'?')+'project='+encodeURIComponent(source);
function taskReadPath(path,key) {const [source,goal,id]=taskParts(key);return sourcePath(path+goal+'/'+id,source);}
function listPath(path=screen==='decisions'?'/decisions':screen==='done'?'/done':'/tasks') {
 if(path==='/decisions')return path+'?'+new URLSearchParams({project:state.project,q:state.query,page:String(state.page)});
 const q=new URLSearchParams({project:state.project,q:state.query,view:path==='/done'?state.doneView:state.boardView,page:String(state.page)});
 return path+'?'+q;
}
const doneView=value=>['tasks','done'].includes(value)?'tasks':'goals';
function boardAddress(path) {
 const url=new URL(path,location.href);
 if(screen==='decisions' && url.pathname.startsWith('/task/') && !url.searchParams.has('from')) {
  for(const [key,value] of new URLSearchParams(home.split('?')[1]||''))if(!url.searchParams.has(key))url.searchParams.set(key,value);
  url.searchParams.set('from','decisions');
 }
 const done=url.pathname==='/done' || url.pathname.startsWith('/task/') && url.searchParams.get('from')==='done';
 if(done){url.searchParams.set('view',doneView(url.searchParams.get('view')));url.searchParams.delete('sort');url.searchParams.delete('dir');url.searchParams.delete('goal');}
 const choices=done?['goals','tasks']:['status','goals','graph'];
 if((['/','/tasks','/done'].includes(url.pathname)||url.pathname.startsWith('/task/') && url.searchParams.get('from')!=='decisions') && !choices.includes(url.searchParams.get('view')))url.searchParams.set('view',done?'goals':state.boardView);
 return url.pathname+url.search+url.hash;
}
function taskAddress(key) {
 const [source,goal,id]=taskParts(key), q=new URLSearchParams(home.split('?')[1]||'');
 q.set('source',source);q.set('from',home.startsWith('/decisions')?'decisions':home.startsWith('/done')?'done':'tasks');
 if(home.startsWith('/decisions') && state.decisionList?.selected)q.set('decision',state.decisionList.selected);
 return '/task/'+goal+'/'+id+'?'+q;
}
