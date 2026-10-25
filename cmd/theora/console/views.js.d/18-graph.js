const graphRef = (t,id) => (t.project?t.project+'/':'')+(id.includes('/')?id:t.goal+'/'+id);
export function graphNodes(all,q='') {
 if(!q)return all;
 const goals=new Set(all.filter(t=>taskMatches(t,q)).map(t=>t.goal));
 const own=all.filter(t=>goals.has(t.goal));
 const refs=new Set(own.flatMap(t=>[...(t.links||[]),...(t.waits||[])].map(id=>graphRef(t,id))));
 return all.filter(t=>goals.has(t.goal) || refs.has(taskKey(t)));
}
export function graphGroups(nodes,goals,q='') {
 const byID=new Map(nodes.map(t=>[taskKey(t),t]));
 return goals.filter(g=>!['done','closed'].includes(g.status)).flatMap(g=>{
  const own=nodes.filter(t=>t.goal===g.id && t.project===g.project);
  if(!own.length || q && !own.some(t=>taskMatches(t,q)))return [];
  const refs=new Set(own.flatMap(t=>[...(t.links||[]),...(t.waits||[])].map(id=>graphRef(t,id))));
  const external=[...refs].map(id=>byID.get(id)).filter(t=>t && t.goal!==g.id);
  return [{g,rows:[...own,...external.map(t=>({...t,links:[],waits:[]}))]}];
 });
}
export async function boardGraph(nodes,goals,q='',cache=new Map()) {
 const groups=graphGroups(nodes,goals,q);
 if(!groups.length)return empty(q?t('일치하는 Task가 없습니다.'):t('열린 Goal이 없습니다.'),q?'filter':'projects');
 return (await Promise.all(groups.map(({g,rows},index)=>graphGoal(rows,g,goals,q,index,cache)))).join('');
}
async function graphGoal(nodes,g,goals,q,index,cache) {
 const layout=await graphLayout(nodes,g,cache), {positions}=layout;
 const namespace=g.project?Array.from(g.project,c=>c.codePointAt(0).toString(16)).join('-')+'-':'';
 const routes=graphRoutes(layout), marker=`graph-arrow-${namespace}${index}`;
 const width=Math.max(layout.width,...routes.flatMap(e=>e.points.map(p=>p[0]+12)));
 const height=Math.max(layout.height,...routes.flatMap(e=>e.points.map(p=>p[1]+12)));
 let edges='', cards='';
 for(const e of routes) {
  if(e.wait) {
   edges+=`<path class="graph-edge wait" d="${e.d}" data-edge-source="${esc(taskKey(e.source.t))}" data-edge-target="${esc(taskKey(e.target.t))}"><title>${esc(t('파일 겹침'))}</title></path>`;
   continue;
  }
  const edgeClass=`graph-edge${e.cross?' cross':''}${e.done?' done':''}`;
  // A solid final segment connects even a dashed cross-Goal line to its head.
  edges+=`<path class="${edgeClass}" d="${e.d}" data-edge-source="${esc(taskKey(e.source.t))}" data-edge-target="${esc(taskKey(e.target.t))}"/><path class="${edgeClass} tip" d="${e.tail}" data-edge-source="${esc(taskKey(e.source.t))}" data-edge-target="${esc(taskKey(e.target.t))}" marker-end="url(#${marker}-${e.tone})"/>`;
 }
 for(const p of positions.values()) {
  const t=p.t, status=taskStatus(t);
  const nodeClass=`class="graph-node${p.outside?' outside':''}${q && taskMatches(t,q)?' match':''}"`;
  const origin=goals.find(origin=>origin.id===t.goal);
  const label=p.outside?`${goalLabel({project:t.project,seq:origin?.seq ?? t.goal_seq,id:t.goal})} · ${taskLabel(t,false)}`:taskLabel(t,false);
  const title=p.outside?`${origin?.title || t.goal_title || t.goal} · ${t.title}`:t.title;
  cards+=`<foreignObject x="${p.x}" y="${p.y}" width="${card.width}" height="${card.height}"><div ${nodeClass} data-task="${esc(taskKey(t))}" data-status="${esc(status)}" tabindex="0" role="button" aria-pressed="false" title="${esc(p.outside?label+' | '+title:taskLabel(t))}"><div class="graph-node-status"><i class="dot ${esc(status)}" aria-hidden="true"></i><span>${esc(statusName(status))}</span></div><div data-user class="mono muted clip">${esc(label)}</div>${clipped(title,'graph-node-title')}${status==='done'?'<span class="graph-stamp" aria-hidden="true">DONE</span>':''}</div></foreignObject>`;
 }
 const markers=['normal','cross','done','highlight'].map(tone=>`<marker id="${marker}-${tone}" markerUnits="userSpaceOnUse" markerWidth="8" markerHeight="8" refX="8" refY="4" orient="auto"><path class="graph-arrow ${tone}" d="M 0 0 L 8 4 L 0 8 Z"/></marker>`).join('');
 const label=[g.project_name,goalLabel(g,true)].filter(Boolean).join(' · ');
 const heading=`<div class="graph-label"><span data-user class="clip read-expand" role="button" tabindex="0" aria-expanded="false" title="${esc(label)}">${esc(label)}</span>${g.stopped?`<span class="chip">${esc(t('종료됨'))}</span>`:''}${goalWaitChips(g.waits_for,goals,g.project)}${bulkExecution(g.execution_ui,false,true)}</div>`;
 return `<section class="graph-goal" data-graph-goal="${esc(goalKey(g))}">${heading}<div class="graph-scroll" data-graph-scroll="${esc(goalKey(g))}"><svg width="${width}" height="${height}" aria-label="${esc(t('{0} Task 의존 그래프',label))}"><defs>${markers}</defs>${edges}<g class="graph-overlay" data-marker="${marker}-highlight" aria-hidden="true"></g>${cards}</svg></div></section>`;
}
export function eventChip(e) {
 let tone='tool';
 if(e.kind==='stage_start')tone='start';
 if(['model_request','model_response'].includes(e.kind))tone='model';
 if(e.kind==='note')tone='note';
 if(e.kind==='tool_result'||e.kind==='tool_call'){
  if(['read_file','list_dir','search','read_output','diff','skill'].includes(e.label))tone='read';
  if(['edit_file','write_file','delete_file'].includes(e.label))tone='write';
  if(e.label==='run')tone='run';
  if(['submit','ask_user','submit_review'].includes(e.label))tone='submit';
  if(e.tone==='error')tone='error';
 }
 else if(e.kind==='needs_input'||e.label==='needs_input'||e.label==='실패'||/fail|error/.test(e.kind)||/fail|error/.test(e.label))tone='error';
   const kindNames={read_output:t('출력'),diff:t('비교'),skill:t('스킬'),submit_review:t('판정'),read_file:t('읽기'),list_dir:t('목록'),search:t('검색'),edit_file:t('수정'),write_file:t('쓰기'),delete_file:t('삭제'),run:t('명령'),submit:t('제출'),ask_user:t('질문'),tool_call:t('도구'),note:t('기록'),모델:t('모델'),'모델 전환':t('전환'),결과:t('결과'),실패:t('실패'),needs_input:t('입력 필요'),operator_answer:t('답변'),operator_action:t('동작')};
  const shown=e.kind==='stage_start'?stageName(e.label):(kindNames[e.label]||t(e.label||''));
  return `<span class="kind-chip kind-${tone}" title="${esc(e.kind)}">${esc(shown)}</span>`;
}
