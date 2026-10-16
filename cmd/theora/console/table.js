// Screen-specific rows and groups stay in views.js; only the frame is shared.
export const columns = {
 goal:{label:'Goal',width:320,min:160}, id:{label:'ID',width:64,min:56}, title:{label:'제목',width:320,min:160},
 status:{label:'상태',width:210,min:140}, attempt:{label:'Attempt',width:80,min:70}, touches:{label:'Touches',width:140,min:80},
 updated:{label:'갱신',width:100,min:80}, commit:{label:'Commit',width:140,min:100}, completed:{label:'완료',width:115,min:100}
};
export const maxWidth=1600;
export const screens = {
 board:['goal','id','title','status','attempt','touches','updated'],
 goals:['id','title','status'], done:['goal','id','title','attempt','commit','completed']
};
export const columnCount = screen => screens[screen].length;
export const storageKey = screen => 'theora.table.'+(screen==='done'?'done':'board');
export function readWidths(screen,storage) {
 try {
  storage??=globalThis.localStorage;
  const data=JSON.parse(storage.getItem(storageKey(screen))), result={};
  if(!data || typeof data!=='object' || Array.isArray(data))return result;
  const ids=screens[screen==='done'?'done':'board'];
  for(const id of ids) {
   const value=data[id];
   if(typeof value==='number' && Number.isFinite(value) && value>=columns[id].min && value<=maxWidth)result[id]=value;
  }
  return result;
 }catch{return {};}
}
function widths(screen) {
 const saved=readWidths(screen);
 return {saved,values:Object.fromEntries(screens[screen].map(id=>[id,saved[id]??columns[id].width]))};
}
// data-width-min selects the static CSS minima: CSP disallows inline styles.
function tableSize(screen,values,fixed) {
 const ids=screens[screen];
 const minimum=ids.reduce((total,id)=>total+(id==='title'?columns.title.min:values[id]),0)+'px';
 return fixed?{width:ids.reduce((total,id)=>total+values[id],0),minimum:''}:{width:'100%',minimum};
}
function sizeHandle(id,value) {
 return `<span class="column-size" data-size="${id}" role="separator" tabindex="0" aria-orientation="vertical" aria-label="${columns[id].label} 열 너비" aria-valuemin="${columns[id].min}" aria-valuemax="${maxWidth}" aria-valuenow="${value}" title="드래그 또는 ← → (Shift: 50px), Home/End. Esc: 취소"></span>`;
}
export function tableFrame(screen, id, rows='') {
 const ids=screens[screen], {saved,values}=widths(screen), size=tableSize(screen,values,ids.some(id=>saved[id]!==undefined));
 return `<div class="table-scroll" tabindex="0" role="region" aria-label="${screen==='done'?'완료':'Task'} 표 가로 스크롤"><table width="${size.width}" data-width-min="${size.minimum}"${saved.title!==undefined?' data-sized="true"':''}${id?` id="${id}"`:''} class="task-table ${screen==='goals'?'goal-board':screen==='done'?'done-table':''}" data-table="${screen}"><colgroup>${ids.map(key=>`<col data-col="${key}"${key==='title'&&saved.title===undefined?'':` width="${values[key]}"`}>`).join('')}</colgroup><thead><tr>${ids.map(key=>`<th scope="col" data-col="${key}">${columns[key].label}${sizeHandle(key,values[key])}</th>`).join('')}</tr></thead><tbody>${rows}</tbody></table></div>`;
}
function applyWidths(table,values,titleFixed,fixed) {
 const ids=screens[table.dataset.table], size=tableSize(table.dataset.table,values,fixed);
 table.setAttribute('width',size.width);table.setAttribute('data-width-min',size.minimum);
 table.toggleAttribute('data-sized',titleFixed);
 for(const id of ids) {
  const col=table.querySelector(`col[data-col="${id}"]`);
  if(id==='title' && !titleFixed)col.removeAttribute('width');else col.setAttribute('width',values[id]);
  table.querySelector(`[data-size="${id}"]`).setAttribute('aria-valuenow',values[id]);
 }
}
// One controller per document; it owns the live gesture, not the rendered handle.
export function bindSizing(root,onEnd) {
 let active=null, suppress=false;
 const handle=event=>event.target.closest?.('.column-size');
 function begin(el,pointer=null,x=0) {
  const table=el.closest('[data-table]'), screen=table.dataset.table, id=el.dataset.size;
  const {saved,values}=widths(screen);
  const start=el.closest('th').getBoundingClientRect().width;
  active={el,table,screen,id,saved,values,start,x,pointer,value:start,changed:false};
  table.setAttribute('data-sizing','true');el.focus({preventScroll:true});
 }
 function change(value) {
  active.value=Math.max(columns[active.id].min,Math.min(maxWidth,Math.round(value)));
  active.changed=true;
  applyWidths(active.table,{...active.values,[active.id]:active.value},active.id==='title'||active.saved.title!==undefined,true);
 }
 function finish(save) {
  if(!active)return;
  const a=active;active=null;if(a.pointer!==null)suppress=true;
  if(save && a.changed) {
   try{globalThis.localStorage.setItem(storageKey(a.screen),JSON.stringify({...a.saved,[a.id]:a.value}));}catch{/* Storage may be disabled; re-read defaults below. */}
  }
  const next=widths(a.screen);
  applyWidths(a.table,next.values,next.saved.title!==undefined,screens[a.screen].some(id=>next.saved[id]!==undefined));
  a.table.removeAttribute('data-sizing');
  if(a.pointer!==null && a.el.hasPointerCapture(a.pointer))a.el.releasePointerCapture(a.pointer);
  onEnd();
 }
 root.addEventListener('pointerdown',event=>{
  const el=handle(event);if(!el || event.button!==0 || active)return;
  event.preventDefault();suppress=false;begin(el,event.pointerId,event.clientX);
  try{el.setPointerCapture(event.pointerId);}catch(error){console.warn('Column pointer capture unavailable:',error.name,error.message);}
 });
 root.addEventListener('pointermove',event=>{
  if(!active || active.pointer!==event.pointerId)return;
  event.preventDefault();change(active.start+event.clientX-active.x);
 });
 root.addEventListener('pointerup',event=>{
  if(!active || active.pointer!==event.pointerId)return;
  event.preventDefault();suppress=true;finish(true);
 });
 for(const type of ['pointercancel','lostpointercapture'])root.addEventListener(type,event=>{
  if(active?.pointer===event.pointerId){suppress=true;finish(false);}
 });
 // A captured drag can end over a task row; consume that click, not the next gesture.
 root.addEventListener('pointerdown',event=>{if(!handle(event))suppress=false;},true);
 root.addEventListener('click',event=>{
  if(handle(event)||suppress){suppress=false;event.preventDefault();event.stopImmediatePropagation();}
 },true);
 root.addEventListener('keydown',event=>{
  if(event.key==='Escape' && active){event.preventDefault();finish(false);return;}
  const el=handle(event), key=event.key;
  if(!el || !['ArrowLeft','ArrowRight','Home','End','Enter'].includes(key))return;
  event.preventDefault();
  if(active?.pointer!==null && active)return;
  if(key==='Enter'){finish(true);return;}
  if(!active)begin(el);
  const step=event.shiftKey?50:10;
  change(key==='Home'?columns[active.id].min:key==='End'?maxWidth:active.value+(key==='ArrowLeft'?-step:step));
 });
 root.addEventListener('keyup',event=>{
  if(active?.pointer===null && ['ArrowLeft','ArrowRight','Home','End'].includes(event.key))finish(true);
 });
 root.addEventListener('focusout',event=>{if(active?.pointer===null && event.target===active.el)finish(true);});
 return {get active(){return active!==null;},cancel(){finish(false);}};
}
