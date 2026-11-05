function paintPagePanel() {
 const project=screen==='projects' && state.projectOpen, priority=priorityPanelShown();
 const panel=$('page-detail'), body=$('page-detail-body'), heading=$('page-detail-heading');
 panel.hidden=!!state.selected || !(project || priority);
 document.querySelector('[data-priority-panel]')?.setAttribute('aria-pressed',String(priority));
 panel.setAttribute('aria-label',priority?t('우선순위'):t('상세 분석'));
 panel.querySelector('.panel-size').setAttribute('aria-label',priority?t('우선순위 패널 폭'):t('프로젝트 상세 폭'));
 if(priority){heading.replaceChildren();paintPriority();}
 else {
  const d=boardData(), p=state.projects.find(p=>p.id===(state.projectDetail||currentProject()));
  const data=p?{...d,project:{...(p.current?state.snapshot.project:{}),...p,repo:sourceViews.get(p.id)?.project?.repo},goals:(d.goals||[]).filter(g=>g.project===p.id),engine:sourceEngine(p.id)}:state.snapshot;
  const expanded=new Set(heading.dataset.projectHead===data.project?.id?[...panel.querySelectorAll('[data-detail-read][aria-expanded=true]')].map(node=>node.dataset.detailRead):[]);
  keepFocus(panel,()=>{
   body.innerHTML=project?V.projectPanel(data,state.projectTab):'';body.priorityHTML=null;
   heading.replaceChildren(...body.querySelectorAll('.project-heading'));heading.dataset.projectHead=data.project?.id||'';
   for(const node of panel.querySelectorAll('[data-detail-read]')) {
    node.setAttribute('aria-expanded',String(expanded.has(node.dataset.detailRead)));
    const read=event=>{if(window.matchMedia('(width < 689px)').matches)V.readExpansion(node,event);};
    node.onclick=read;node.onkeydown=read;
   }
  });
 }
 for(const button of document.querySelectorAll('[data-project]'))button.closest('tr')?.classList.toggle('selected',button.dataset.project===(state.projectDetail||currentProject()));
 sizePanels();paintIcons();
}
function openProjectPanel(button) {
 clearTaskDetail(false);
 state.projectDetail=button.dataset.project;state.projectOpen=true;
 if(projectEntry)projectOpener=button;
 else {captureListPlace();projectOpener=button;projectEntry=true;address(location.pathname+location.search,'push');}
 paintPagePanel();
}
function returnProjectFocus() {
 const opener=projectOpener;projectOpener=null;
 const node=opener?.isConnected?opener:projectRow(state.projectDetail);
 node?.focus({preventScroll:true});
}
function closeProjectPanel() {
 if(screen==='tasks' && state.priorityPanel){togglePriorityPanel();return;}
 const pushed=projectEntry;projectEntry=false;
 state.projectOpen=false;$('page-detail').classList.remove('expanded');
 // The panel's own entry becomes the list again, so back is not trapped on a closed panel.
 if(pushed)address(location.pathname+location.search,'replace');
 paintPagePanel();returnProjectFocus();
}
