Object.assign(state,{decisionList:null});
onScreen('decisions',{title:t('결정'),list:true,search:true,projectQuery:false,
 match:(path,query)=>path==='/decisions'||path.startsWith('/task/')&&query.get('from')==='decisions',
 paths:['/decisions'],enter:(previous,query)=>{
  const project=query.has('project')?(query.get('project')||currentProject()):(routeTask?query.get('source'):'')||state.project||currentProject();
  if(state.decisionList?.project!==project)state.decisionList={project,goal:'',verdict:'',order:{},returnSeq:(query.get('source')||currentProject())===project?query.get('decision')||'':'',key:'',rows:null,total:0,goals:[],dirty:true,busy:null,error:'',at:''};
  state.project=project;
  if(previous!=='decisions')state.decisionList.dirty=true;
  home=listPath('/decisions');
 },draw:decisionListScreen});
function decisionListRows(data) {
 const order=data.order,values=row=>({seq:row.seq,goal:row.goal_title||row.goal,task:row.task_title||row.task,situation:row.situation,choice:row.choice,verdict:V.decisionVerdict(row.verdict),at:row.at});
 return [...(data.rows||[])].sort((a,b)=>{
  if(!order.sort)return 0;
  const x=values(a)[order.sort],y=values(b)[order.sort];
  const n=order.sort==='seq'?(BigInt(x)>BigInt(y)?1:BigInt(x)<BigInt(y)?-1:0):String(x).localeCompare(String(y),langCode,{numeric:true});
  return order.dir==='desc'?-n:n;
 });
}
function focusDecisionRow() {
 const rows=[...$('content').querySelectorAll('[data-decision-row]')];
 (rows.find(node=>node.dataset.decisionRow===state.decisionList?.returnSeq)||$('content').querySelector('.table-scroll'))?.focus({preventScroll:true});
}
function decisionListVisible() {return !document.hidden && $('content-wrap').checkVisibility();}
function captureDecisionListPlace() {
 const data=state.decisionList;
 if(screen!=='decisions' || !data || !$('content').querySelector('[data-decision-list]'))return;
 if(!decisionListVisible()){data.occluded=true;return;}
 data.place={top:$('content-wrap').scrollTop,left:$('content').querySelector('.table-scroll')?.scrollLeft||0};
}
$('content-wrap').addEventListener('scroll',captureDecisionListPlace,true);
function paintDecisionList() {
 const data=state.decisionList,box=$('content');if(screen!=='decisions'||!data)return;
 if(!decisionListVisible()){data.occluded=true;return;}
 const html=V.decisionList(data,decisionListRows(data),state.query,state.page),wrap=$('content-wrap'),scroll=box.querySelector('.table-scroll');
 const place=data.occluded||!scroll?data.place:{top:wrap.scrollTop,left:scroll.scrollLeft};
 if(box.dataset.decisionHTML!==html || !box.querySelector('[data-decision-list]')) {
  keepFocus(box,()=>{box.innerHTML=html;tableSizing.layout();},{others:[()=>box.querySelector('.table-scroll')]});
  box.dataset.decisionHTML=html;
 }
 wrap.scrollTop=place?.top||0;
 const next=box.querySelector('.table-scroll');if(next)next.scrollLeft=place?.left||0;
 data.place=place;data.occluded=false;
 const target=new URL(location.href).searchParams.get('decision');
 for(const row of box.querySelectorAll('[data-decision-row]'))row.classList.toggle('selected',state.selected===row.dataset.decisionTask && row.dataset.decisionRow===target);
 if(detailReturn){detailReturn=null;focusDecisionRow();}
}
async function decisionListScreen(serial) {
 const data=state.decisionList;
 if(!data.project){data.project=state.project=currentProject();home=listPath('/decisions');browseHeader();}
 const query=new URLSearchParams({project:state.project,q:state.query,page:String(state.page)});
 if(data.goal)query.set('goal',data.goal);if(data.verdict)query.set('verdict',data.verdict);
 const key=String(query),owner=addressKey;
 if(data.key!==key){data.key=key;data.rows=null;data.total=0;data.at='';data.error='';data.place=null;data.dirty=true;}
 const current=()=>screen==='decisions' && data===state.decisionList && data.key===key && owner===addressKey && serial===state.serial;
 paintDecisionList();
 if(document.hidden)return;
 if(data.busy?.owner===owner && data.busy?.serial===serial)return data.busy.request;
 if(data.busy)data.dirty=true;
 if(data.dirty) {
  const pending={owner,serial};data.busy=pending;data.dirty=false;paintDecisionList();
  pending.request=(async()=>{
   try {
    const page=await get('/api/decisions?'+query);
    if(!current())return;
    if(page.project!==data.project)throw new Error(t('결정 출처가 일치하지 않습니다.'));
    data.rows=page.rows;data.total=page.total;data.goals=page.goal_options;data.error='';data.at=new Date().toISOString();
   }catch(error){if(current()&&!error.cancelled)data.error=error.message;}
   finally{if(data.busy===pending){data.busy=null;if(!current())data.dirty=true;}if(current())paintDecisionList();}
  })();
  await pending.request;
  if(current() && data.dirty)return decisionListScreen(serial);
 }
 if(current() && !document.hidden)await routeDetail();
}
function changeDecisionList() {
 state.page=1;state.decisionList.returnSeq='';home=listPath('/decisions');
 navigate(home).catch(fail);
}
function clearDecisionFilters() {
 state.decisionList.goal='';state.decisionList.verdict='';state.query='';$('search').value='';changeDecisionList();
}
$('content').addEventListener('change',event=>{
 const field=event.target.dataset.decisionFilter;if(!field||screen!=='decisions')return;
 state.decisionList[field]=event.target.value;changeDecisionList();
});
$('content').addEventListener('click',event=>{
 if(screen!=='decisions')return;
 const page=event.target.closest('[data-decisions-page]');
 if(page){state.page=Number(page.dataset.decisionsPage);navigate(listPath('/decisions')).catch(fail);return;}
 if(event.target.closest('[data-decisions-refresh]')){state.decisionList.dirty=true;view(state.serial).catch(fail);return;}
 const row=event.target.closest('[data-decision-row]');if(!row || event.target.closest('a,button,time'))return;
 state.decisionList.returnSeq=row.dataset.decisionRow;
 openTask(row.dataset.decisionTask,true,row,row.dataset.decisionRow).then(paintDecisionList).catch(fail);
});
$('content').addEventListener('keydown',event=>{
 const row=event.target.closest('[data-decision-row]');
 if(screen==='decisions' && row===event.target && ['Enter',' '].includes(event.key)){event.preventDefault();row.click();}
});
