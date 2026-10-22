Object.assign(state,{navigation:0,project:'',source:'',query:'',projects:[],browse:null,taskRef:'',projectDetail:'',doneView:'goals',doneOpen:new Set(),graphCache:new Map(),graphPick:null,pageFocus:null});
let route, routeTask, home, screen;
// A detail remembers the list item that opened it, so leaving it returns there.
let detailOpener=null, detailReturn=null, detailHome='', detailGoal='';
// The project panel opened from the list is its own history entry, so back returns to the list.
let projectEntry=false, projectOpener=null;
// A list keeps its reading position while a detail or report is open (§18.4).
let listPlace=null;
// Observed run headings: the set is the owner of the observation, so it can release each one.
const runHeads=new Set();
const runHeadWatch=typeof ResizeObserver==='function'?new ResizeObserver(entries=>{
 for(const entry of entries||[])measureRunHead(entry?.target);
 pruneRunHeads();
}):null;
const projectRow=id=>[...document.querySelectorAll('#content [data-project]')].find(button=>button.dataset.project===id)||null;
// Each scroll box keeps its own identity, so a Goal that vanished while the detail was open
// cannot hand its reading position to a surviving box.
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
// The list repainted by a return gets each of its own boxes and the page offset back.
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
// History and popstate share the same boundary, including row-opened details.
function address(path,mode='push') {
 if(path!==undefined)history[mode==='push'?'pushState':'replaceState'](null,'',path);
 if(addressKey===location.href)return;
 // The list being left keeps its reading position for the return (§18.4).
 captureListPlace(addressKey);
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
function listPath(path=screen==='done'?'/done':'/tasks') {
 const q=new URLSearchParams({project:state.project,q:state.query,view:path==='/done'?state.doneView:state.boardView,page:String(state.page)});
 return path+'?'+q;
}
const doneView=value=>['tasks','done'].includes(value)?'tasks':'goals';
function boardAddress(path) {
 const url=new URL(path,location.href);
 const done=url.pathname==='/done' || url.pathname.startsWith('/task/') && url.searchParams.get('from')==='done';
 if(done){url.searchParams.set('view',doneView(url.searchParams.get('view')));url.searchParams.delete('sort');url.searchParams.delete('dir');url.searchParams.delete('goal');}
 const choices=done?['goals','tasks']:['status','goals','graph'];
 if((['/','/tasks','/done'].includes(url.pathname)||url.pathname.startsWith('/task/')) && !choices.includes(url.searchParams.get('view')))url.searchParams.set('view',done?'goals':state.boardView);
 return url.pathname+url.search+url.hash;
}
function taskAddress(key) {
 const [source,goal,id]=taskParts(key), q=new URLSearchParams(home.split('?')[1]||'');
 q.set('source',source);q.set('from',home.startsWith('/done')?'done':'tasks');
 return '/task/'+goal+'/'+id+'?'+q;
}
