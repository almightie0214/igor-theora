function paintPagePanel() {
 const project=screen==='projects' && state.projectOpen;
 $('page-detail').hidden=!!state.selected || !project;
 const d=boardData(), p=state.projects.find(p=>p.id===(state.projectDetail||currentProject()));
 const data=p?{...d,project:p.current?{...state.snapshot.project,...p}:p,goals:(d.goals||[]).filter(g=>g.project===p.id),engine:p.current?state.snapshot.engine:{}}:state.snapshot;
 $('page-detail-body').innerHTML=project?V.projectPanel(data,state.projectTab):'';
 for(const button of document.querySelectorAll('[data-project]'))button.closest('tr')?.classList.toggle('selected',button.dataset.project===(state.projectDetail||currentProject()));
 sizePanels();paintIcons();
}
// The panel is its own history entry: opening pushes it, so back and close return to the list.
function openProjectPanel(button) {
 clearTaskDetail(false);
 state.projectDetail=button.dataset.project;state.projectOpen=true;
 // The list keeps its reading position for the return; only the first open pushes an entry.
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
 const pushed=projectEntry;projectEntry=false;
 state.projectOpen=false;$('page-detail').classList.remove('expanded');
 // The panel's own entry becomes the list again, so back is not trapped on a closed panel.
 if(pushed)address(location.pathname+location.search,'replace');
 paintPagePanel();returnProjectFocus();
}
