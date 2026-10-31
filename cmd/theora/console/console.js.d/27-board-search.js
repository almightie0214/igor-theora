let boardSearch=null;
function boardSearchKey() {
 return screen==='tasks' && state.query?JSON.stringify([state.query,state.project,state.projects.filter(p=>!p.error).map(p=>p.id).sort()]):'';
}
function syncBoardSearch() {
 const key=boardSearchKey();
 if(boardSearch?.key!==key) {
  boardSearch?.busy?.controller?.abort();
  boardSearch=key?{key,q:state.query,project:state.project,dirty:true,result:null,keys:new Set(),busy:null,error:'',at:''}:null;
 }
 const busy=boardSearch?.busy;
 if(busy && (busy.owner!==addressKey || busy.serial!==state.serial)) {
  busy.controller?.abort();boardSearch.busy=null;boardSearch.dirty=true;
 }
 if(!boardSearch)$('board-search-status')?.remove();
 return boardSearch;
}
function boardSearchChanged(message,base=false) {
 const data=syncBoardSearch();if(!data)return;
 const tables=message?.tables||[], source=message?.project;
 if(tables.includes('projects') || (!data.project || !source || source===data.project) && (base || tables.some(name=>['tasks','goals','task_edges'].includes(name))))data.dirty=true;
}
function searchRow(row,data) {
 return {...row,search_query:state.query.toLowerCase(),search_match:!!data?.result && data.keys.has(V.taskKey(row))};
}
function paintBoardSearch() {
 const data=syncBoardSearch();let node=$('board-search-status');
 if(!data){node?.remove();return false;}
 const partial=data.result?.partial, errors=partial?[data.result.registry_error,...data.result.projects.filter(p=>p.error).map(p=>p.name+': '+p.error)].filter(Boolean).join(' · '):'';
 const error=data.error || (partial?t('일부 프로젝트 조회 불가: {0}',errors):'');
 const blocked=!data.result || !data.keys.size && !!error;
 if(blocked)$('content').innerHTML=error?'':V.skeleton();
 node=$('board-search-status');
 if(!node){node=document.createElement('p');node.id='board-search-status';node.setAttribute('role','status');$('content').prepend(node);}
 const html=(data.busy?`<span class="refreshing" aria-label="${V.esc(t('새로고침 중'))}">${V.icons.spinner}</span>`:'')+(error?V.stale(data.at,error)+` <span class="error-text">${V.esc(error)}</span>`:'');
 if(node.innerHTML!==html)node.innerHTML=html;
 node.hidden=!data.busy && !error;
 return blocked;
}
function loadBoardSearch() {
 const data=syncBoardSearch();
 if(!data || document.hidden)return Promise.resolve();
 if(data.busy)return data.busy.promise;
 if(!data.dirty)return Promise.resolve();
 const read={owner:addressKey,serial:state.serial,controller:null,promise:null};data.busy=read;
 const current=()=>boardSearch===data && data.key===boardSearchKey() && read.owner===addressKey && read.serial===state.serial && data.busy===read;
 read.promise=boardSearchRounds(data,read,current).finally(()=>{
  if(data.busy!==read)return;
  const valid=current();data.busy=null;
  if(boardSearch!==data || data.key!==boardSearchKey())return;
  if(!valid){data.dirty=true;return loadBoardSearch();}
  paintSearchBoard();
 });
 rebuildBoard();paintBoardSearch();return read.promise;
}
async function boardSearchRounds(data,read,current) {
 do {
  data.dirty=false;
  try {
   const request=get('/api/project-search?'+new URLSearchParams({project:data.project,q:data.q}));
   read.controller=liveReads.get(readID)?.controller;
   const result=await request;
   if(!current())return;
   data.result=result;data.keys=new Set(result.matches.map(V.taskKey));data.error='';data.at=new Date().toISOString();
  }catch(error){
   if(!current())return;
   if(error.cancelled){data.dirty=true;return;}
   data.error=error.jsonSource?'JSON · '+error.jsonSource+' · '+error.message:error.message;
   if(!document.hidden){paintBoardSearch();fail(error,'board-search');}
  }
  if(current() && !document.hidden)paintSearchBoard();
 }while(current() && data.dirty && !document.hidden);
}
function paintSearchBoard() {
 if(screen!=='tasks' || document.hidden)return;
 rebuildBoard();board();
}
