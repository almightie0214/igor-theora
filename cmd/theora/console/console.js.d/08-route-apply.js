const design=D.create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun,toast);
onScreen('compare',{title:t('비교'),list:true,match:path=>path==='/compare'||/^\/compare\/report\/[a-z0-9-]{1,24}$/.test(path),
 paths:['/compare',/^\/compare\/report\/[a-z0-9-]{1,24}$/],draw:serial=>drawCompare(serial)});
onScreen('design',{title:t('대화'),match:path=>path==='/design'||/^\/design\/\d+$/.test(path),paths:['/design',/^\/design\/[1-9]\d*$/],
 draw:serial=>{const path=route,id=Number(route.split('/')[2]||0),source=state.source||(id?currentProject():state.project);const engine=sourceViews.get(source)?.engine||state.snapshot.engine;return design.draw($('content'),id,engine.state,()=>screen==='design'&&route===path&&serial===state.serial,{source,projects:state.projects});}});
onScreen('settings',{title:t('설정'),match:path=>path.startsWith('/settings'),
 paths:['/settings','/settings/accounts','/settings/roles','/settings/execution','/settings/mcp','/settings/chat','/settings/notify','/settings/theme','/settings/gestures'],
 enter:(previous,query)=>{if(previous!=='settings'){state.settingsDirty=true;if(state.snapshot)refreshQuota();}
  const tab=route.split('/')[2]||'accounts';if(tab!==state.settingsTab){state.settingsTab=tab;state.settingsNav=false;}},
 draw:(serial,redraw)=>settingsScreen(serial,redraw)});
onScreen('tasks',{title:t('Task 보드'),list:true,match:(path,query)=>path.startsWith('/task/')?!['done','decisions'].includes(query.get('from')):path==='/'||path==='/tasks',
 counts:true,pageTools:true,search:true,paths:['/','/tasks',/^\/task\/[^/]+\/[^/]+$/],
 enter:()=>{home=listPath(home);},draw:async serial=>{if(!await readBoard(serial))return;await board();await routeDetail();}});
onScreen('done',{title:t('작업 이력'),list:true,match:(path,query)=>path==='/done'||(path.startsWith('/task/')&&query.get('from')==='done'),
 counts:true,pageTools:true,search:true,paths:['/done',/^\/task\/[^/]+\/[^/]+$/],
 enter:(previous,query)=>{const view=query.get('view');
  state.doneView=doneView(view);state.doneReveal=!!routeTask&&state.doneView==='goals';home=listPath(home);},
 draw:serial=>doneScreen(serial)});
onScreen('projects',{title:t('프로젝트'),list:true,match:path=>path==='/projects',summary:true,paths:['/projects'],
 draw:async serial=>{if(!await readBoard(serial))return;paintProjects();paintPagePanel();}});
function applyRoute(firstSend=null) {
 $('gesture-dialog')?.close();
 clearAreaError();
 const continued=firstSend && route==='/design' && location.pathname==='/design/'+firstSend.chat && firstSend.current();
 if(continued)firstSend.adopt();
 const previous=screen;
 if(route==='/settings/theme'){applyTheme(savedTheme);themePaint=null;}
 route=location.pathname;
 routeTask=route.startsWith('/task/')?route.slice('/task/'.length):'';
 state.runFocus=routeTask?new URLSearchParams(location.search).get('run')||'':'';
 if(!/^[1-9]\d*$/.test(state.runFocus))state.runFocus='';
 const query=new URLSearchParams(location.search),picked=matchedScreen(route,query)||screenByName('tasks');
 closeColumnFilter();
 if(picked.projectQuery!==false){if(state.project!==(query.get('project')||''))resetTables();state.project=query.get('project')||'';}
 state.source=query.get('source')||'';state.query=query.get('q')||'';state.browse=null;
 state.page=Math.max(1,Number(query.get('page'))||1);
 if(route!=='/done' && query.get('from')!=='done' && ['status','goals','graph'].includes(query.get('view')))state.boardView=query.get('view');
 $('search').value=state.query;
 home=routeTask?(query.get('from')==='decisions'?'/decisions':query.get('from')==='done'?'/done':'/tasks'):route;
 screen=picked.name;
 syncBoardSearch();
 if(screen!=='tasks' || state.boardView!=='graph'){state.graphPick=null;state.graphCache.clear();}
 picked?.enter?.(previous, query);
 if(route!=='/settings/execution'){state.cacheLoaded=null;state.cacheReport=null;}
 if(screen!=='projects'){projectEntry=false;projectOpener=null;}
 const closing=state.selected?{element:detailOpener,task:state.selected,home:detailHome,goal:detailGoal}:null;
 if(!routeTask || state.selected!==[state.source||currentProject(),routeTask].filter(Boolean).join('/')){
  clearTaskDetail(false);
  if(closing && !routeTask && ['tasks','done','decisions'].includes(screen) && closing.home===location.href)detailReturn=closing;
 }
 $('title').textContent=picked?.title??'';document.body.dataset.screen=screen;
 $('counts').hidden=!picked?.counts;
 $('page-tools').hidden=!picked?.pageTools;
 $('page-summary').hidden=!picked?.summary;
 resetToolbar();
 paintCreate();
 $('project-operations').hidden=true;
 $('page-tools').replaceChildren();$('page-summary').replaceChildren();
 tableSizing.cancel();
 if(screen!=='compare')state.pageFocus=null;
 if(!continued && !(previous==='design' && screen==='design') && !(previous==='decisions' && screen==='decisions'))$('content').replaceChildren();$('page-detail').hidden=true;
 $('search').hidden=!picked?.search;$('project-filter').hidden=!picked?.search;
 for(const link of document.querySelectorAll('#sidebar nav a,#bottom-tabs a,#bottom-menu a'))link.classList.toggle('active',link.getAttribute('href')==='/'+screen);
 syncPolling();paintDesignUnread();
}
async function leaveSettings() {
 if(state.dragging)return false;
 clearTimeout(state.saveTimer);state.saveTimer=null;
 while(state.saveBusy || state.saveQueue.size) {
  if(state.dragging)return false;
  clearTimeout(state.saveTimer);state.saveTimer=null;
  await flushSettings();
 }
 return !state.dragging;
}
async function navigate(path,firstSend=null) {
 cancelMouseGesture();cancelPullRefresh();
 const move=++state.navigation;
 if(!await leaveSettings() || move!==state.navigation)return;
 if(firstSend && (route!=='/design' || !Number.isSafeInteger(firstSend.chat) || firstSend.chat<=0 || new URL(path,location.href).pathname!=='/design/'+firstSend.chat || !firstSend.current()))return;
 const serial=++state.serial;
 // Leaving an open project panel replaces its entry, so the list stays one step back.
 const replaceEntry=projectEntry;
 if(replaceEntry){projectEntry=false;projectOpener=null;}
 if(new URL(path,location.href).pathname.startsWith('/design')){const url=new URL(path,location.href);if(!url.searchParams.has('project'))url.searchParams.set('project',state.project);path=url.pathname+url.search;}
 path=boardAddress(path);
 try {address(path,replaceEntry?'replace':'push');applyRoute(firstSend);await view(serial,true);restoreListPlace();}
 catch(error){if(!error.cancelled)throw error;}
}
navigator.serviceWorker?.addEventListener('message',event=>{
 if(event.data?.type!=='theora-open' || typeof event.data.url!=='string')return;
 let url;try{url=new URL(event.data.url,location.href);}catch(_){return;}
 if(url.origin!==location.origin || !consolePath(url.pathname))return;
 if(/^\/design\/[1-9]\d*$/.test(url.pathname) && url.pathname===location.pathname && url.searchParams.get('source')===new URLSearchParams(location.search).get('source'))return;
 navigate(url.pathname+url.search+url.hash).catch(fail);
});
window.addEventListener('message',event=>{
 const height=event.data?.mdVisualHeight;
 if(!Number.isFinite(height) || height<0)return;
 const frame=[...document.querySelectorAll('iframe.md-visual')].find(frame=>frame.contentWindow===event.source);
 if(frame)frame.style.height=Math.min(height,800)+'px';
});
window.addEventListener('popstate',async()=>{
 const leavingProject=projectEntry;
 if(leavingProject){projectEntry=false;state.projectOpen=false;}
 address();
 if(!state.snapshot){applyRoute();return;}
 const move=++state.navigation;
 if(!await leaveSettings() || move!==state.navigation)return;
 const serial=++state.serial;
 applyRoute();try{await view(serial,true);restoreListPlace();if(leavingProject)returnProjectFocus();}catch(error){if(serial===state.serial)fail(error);}
});
function consolePath(path) {
 return screens.some(item=>(item.paths||[]).some(p=>p instanceof RegExp?p.test(path):p===path));
}
function taskRunLink(url) {
 return /^\/task\/[^/]+\/[^/]+$/.test(url.pathname) && [...url.searchParams.keys()].every(key=>key==='run') && /^[1-9]\d*$/.test(url.searchParams.get('run')||'');
}
function focusTaskRun(box) {
 if(!state.runFocus)return;
 const section=$('log-run-'+state.runFocus);
 if(section && box.contains(section)) {
  detailTab('log');
  for(const line of section.querySelectorAll('.event[aria-expanded="false"]'))toggleEventDetail(line);
  section.scrollIntoView({block:'center'});
 }
 state.runFocus='';
}
function updateRetroStatus(retro) {
 if(!state.settings)return;
 for(const key of ['next','last','running','configured'])state.settings.retro[key]=retro[key];
 const box=$('retro-status');if(box)box.innerHTML=V.retroStatus(state.settings.retro);
}
document.addEventListener('change',event=>{
 if(!event.target.matches('[data-retro]'))return;
 state.settings.retro[event.target.dataset.retro]=event.target.value;autosave('retro');
});
