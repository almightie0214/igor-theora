function resetDecisionTab() {
 const seq=new URL(location.href).searchParams.get('decision')||'';
 state.decision={key:state.selected,target:seq,page:1,rows:null,total:0,open:new Set(),items:new Map(),dirty:true,full:true,busy:null,serial:0,error:'',at:''};
 $('detail-decisions').replaceChildren();delete $('detail-decisions').dataset.html;
 if(/^[1-9]\d*$/.test(seq)){state.decision.open.add(seq);state.detailTab='decision';}
}
function decisionTabAddress() {
 const data=state.decision;if(!data)return;
 const seq=new URL(location.href).searchParams.get('decision')||'';
 if(/^[1-9]\d*$/.test(seq)){
  if(seq!==data.target)data.open.clear();
  data.open.add(seq);state.detailTab='decision';
 }
 data.target=seq;
 data.serial++;data.dirty=true;data.full=true;detailTab(state.detailTab);
}
function paintDecisionTab() {
 const data=state.decision,box=$('detail-decisions');if(!data || box.hidden || $('detail').hidden || document.hidden)return;
 const html=V.decisionTab(data);
 if(box.dataset.html===html)return;
 const top=box.scrollTop,active=box.contains(document.activeElement)?document.activeElement?.dataset.decisionFocus:null;
 const scrolls=new Map([...box.querySelectorAll('[data-decision-scroll]')].map(node=>[node.dataset.decisionScroll,[node.scrollLeft,node.scrollTop]]));
 const folds=new Map([...box.querySelectorAll('[data-decision-fold]')].map(node=>[node.dataset.decisionFold,node.open]));
 box.innerHTML=html;box.dataset.html=html;
 for(const node of box.querySelectorAll('[data-decision-fold]'))node.open=folds.get(node.dataset.decisionFold)||false;
 for(const node of box.querySelectorAll('[data-decision-scroll]')){const place=scrolls.get(node.dataset.decisionScroll);if(place){node.scrollLeft=place[0];node.scrollTop=place[1];}}
 if(active && !box.hidden){
  const nodes=[...box.querySelectorAll('[data-decision-focus]')];
  const target=nodes.find(node=>node.dataset.decisionFocus===active)||nodes.find(node=>node.dataset.decisionFocus===active.split(':')[0]+':head')||nodes.find(node=>node.dataset.decisionFocus==='refresh');
  target?.focus({preventScroll:true});
 }
 box.scrollTop=top;
}
function invalidateDecisionTab() {
 if(!state.decision)return;
 state.decision.dirty=true;state.decision.full=true;
 return loadDecisionTab();
}
function loadDecisionTab() {
 const data=state.decision;
 if(!data || !state.task || !state.selected || state.detailTab!=='decision' || document.hidden)return;
 if(data.busy)return data.busy;
 if(!data.dirty)return;
 const owner=addressKey,detail=state.detailSerial;
 const current=()=>data===state.decision && data.key===state.selected && detail===state.detailSerial && owner===addressKey;
 data.busy=decisionTabRounds(data,current).finally(()=>{
  data.busy=null;
  if(current()){paintDecisionTab();if(data.dirty)loadDecisionTab();}
 });
 paintDecisionTab();return data.busy;
}
async function decisionTabRounds(data,current) {
 do {
  data.dirty=false;
  const serial=data.serial,[project,goal,task]=data.key.split('/');
  const full=data.full;data.full=false;
  if(full)for(const seq of data.items.keys())if(!data.open.has(seq))data.items.delete(seq);
  const query=new URLSearchParams({project,goal,task,page:String(data.page)}),seqs=[...data.open].filter(seq=>full || !data.items.has(seq));
  if(!full && data.rows && !seqs.length)return;
  const pageRead=full || !data.rows?get('/api/decisions?'+query):{project,rows:data.rows,total:data.total};
  try {
   const [page,...items]=await Promise.all([pageRead,...seqs.map(seq=>get(sourcePath('/api/decision/'+seq,project)))]);
   if(!current())return;
   if(serial!==data.serial){data.full ||= full;continue;}
   if(page.project!==project)throw new Error(t('다른 Task의 결정입니다.'));
   data.rows=page.rows;data.total=page.total;
   for(let i=0;i<seqs.length;i++) {
    const item=items[i];
    data.items.set(seqs[i],item.project===project && item.goal===goal && item.task===task?item:null);
   }
   data.error='';data.at=new Date().toISOString();
  }catch(error){
   if(!current())return;
   if(serial!==data.serial){data.full ||= full;continue;}
   if(!error.cancelled)data.error=error.message;
  }
  if(current())paintDecisionTab();
 }while(current() && data.dirty && state.detailTab==='decision' && !document.hidden);
}
$('detail-decisions').addEventListener('click',event=>{
 const button=event.target.closest('button'),data=state.decision;if(!button || !data)return;
 if(button.dataset.decisionSeq){
  const seq=button.dataset.decisionSeq;
  if(data.open.has(seq))data.open.delete(seq);else data.open.add(seq);
 }else if(button.dataset.decisionPage){
  data.page=Number(button.dataset.decisionPage);data.rows=null;data.error='';
 }else if(button.hasAttribute('data-decision-refresh'))data.full=true;
 else return;
 data.serial++;data.dirty=true;paintDecisionTab();loadDecisionTab();
});
