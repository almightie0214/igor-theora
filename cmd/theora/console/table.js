// Screen-specific rows and groups stay in views.js; only the frame is shared.
export const columns = {
 id:{label:'ID',width:80,min:64}, goal:{label:'Goal',width:240,min:120}, task:{label:'제목',min:200}, stage:{label:'진행',width:240,min:140},
 status:{label:'상태',width:220,min:140}, attempt:{label:'시도',width:80,min:64},
 commit:{label:'Commit',width:140,min:96}, completed:{label:'완료',width:115,min:90}, actions:{label:'동작',width:128,min:128},
 account:{label:'계정',width:240,min:160}, usage:{label:'사용량',min:430}, detail:{label:'상세',width:264,min:140}, accountActions:{label:'동작',width:150,min:150}
};
export const maxWidth=1600;
export const screens = {
 board:['id','task','goal','stage','actions'],
 goals:['id','task','status','actions'], done:['goal','id','task','attempt','commit','completed'],
 accounts:['account','usage','detail','accountActions']
};
// Screen rules: the column that takes the remaining area, the stored width columns, the resize handles
// (each handle trades width with its pair column) and sortable/filterable heads.
const rules = {
 board:{room:'task',saved:['id','goal','stage','status'],sorts:['id','task','goal'],filters:['goal']},
 goals:{room:'task',saved:['id','goal','stage','status'],sorts:['id','task','status'],filters:['status']},
 done:{room:'task',saved:['goal','id','attempt','commit','completed'],sorts:['goal','task','attempt','completed'],filters:['goal']},
 accounts:{room:'usage',saved:['account','detail','accountActions'],handles:['account','usage','detail'],pairs:{account:'usage',usage:'detail',detail:'accountActions'},sorts:[],filters:[]}
};
const handlesOf = screen => rules[screen].handles ?? rules[screen].saved;
const pairOf = (screen,id) => rules[screen].pairs?.[id] ?? rules[screen].room;
// The columns a gesture on this handle stores: the handle itself and its pair, when either is stored.
const savedOf = (screen,id) => [id,pairOf(screen,id)].filter(key=>rules[screen].saved.includes(key));
export const columnCount = screen => screens[screen].length;
export const storageKey = screen => 'theora.table.'+(screen==='done'||screen==='accounts'?screen:'board');
export function readWidths(screen,storage) {
 try {
  storage??=globalThis.localStorage;
  const data=JSON.parse(storage.getItem(storageKey(screen))), result={};
  if(!data || typeof data!=='object' || Array.isArray(data))return result;
  for(const id of rules[screen].saved) {
   const value=data[id];
   if(typeof value==='number' && Number.isFinite(value) && value>=columns[id].min && value<=maxWidth)result[id]=value;
  }
  return result;
 }catch{return {};}
}
const fixedColumns=screen=>screens[screen].filter(id=>id!==rules[screen].room);
// Stored preferences never change when a narrower area scales the fixed columns.
export function fitWidths(screen,area,saved={}) {
 const ids=fixedColumns(screen), room=rules[screen].room, roomMin=columns[room].min;
 const space=Math.max(ids.reduce((n,id)=>n+columns[id].min,0),area-roomMin);
 const desired=Object.fromEntries(ids.map(id=>[id,saved[id]??columns[id].width]));
 const sum=scale=>ids.reduce((n,id)=>n+Math.max(columns[id].min,desired[id]*scale),0);
 let low=0,high=1;
 if(sum(1)>space)for(let n=0;n<40;n++){const mid=(low+high)/2;if(sum(mid)>space)high=mid;else low=mid;}
 else low=1;
 const values=Object.fromEntries(ids.map(id=>[id,Math.max(columns[id].min,desired[id]*low)]));
 values[room]=Math.max(roomMin,area-Object.values(values).reduce((n,v)=>n+v,0));
 return values;
}
function resizeRange(screen,values,id) {
 const pair=pairOf(screen,id), saved=rules[screen].saved, span=values[id]+values[pair];
 const low=Math.max(columns[id].min, saved.includes(pair) ? span-maxWidth : -Infinity);
 const high=Math.min(saved.includes(id) ? maxWidth : Infinity, span-columns[pair].min);
 return {low, high:Math.max(low,high)};
}
function sizeHandle(id,screen,value) {
 if(!handlesOf(screen).includes(id))return '';
 return `<span class="column-size" data-size="${id}" role="separator" tabindex="0" aria-orientation="vertical" aria-label="${columns[id].label} 열 너비" aria-valuemin="${columns[id].min}" aria-valuemax="${maxWidth}" aria-valuenow="${value}" title="드래그 또는 왼쪽/오른쪽 키 (Shift: 50px), Home/End. Esc: 취소"></span>`;
}
function columnHead(key,screen,saved,order) {
 const sortable=rules[screen].sorts.includes(key), active=order.sort===key, count=order.filters?.[key]?.size||0;
 const label=sortable?`<button class="column-sort" data-sort="${key}">${columns[key].label}${active?`<span class="chevron ${order.dir==='asc'?'up':''}">${order.arrow||''}</span>`:''}</button>`:columns[key].label;
 const filter=rules[screen].filters.includes(key)?`<button class="icon-btn column-filter" data-column-filter="${key}" aria-label="${columns[key].label} 필터${count?` · ${count}개 선택`:''}" aria-haspopup="listbox" aria-expanded="false" aria-pressed="${!!count}">${order.filterIcon||''}</button>`:'';
 return `<th scope="col" data-col="${key}"${sortable?` aria-sort="${active?(order.dir==='asc'?'ascending':'descending'):'none'}"`:''}>${label}${filter}${sizeHandle(key,screen,saved[key]??columns[key].width??columns[key].min)}</th>`;
}
export function tableCols(screen) {
 const saved=readWidths(screen), room=rules[screen].room;
 return `<colgroup>${screens[screen].map(key=>`<col data-col="${key}"${key===room?'':` width="${saved[key]??columns[key].width}"`}>`).join('')}</colgroup>`;
}
export function tableHead(screen,order={}) {
 order={sort:screen==='done'?'completed':'id',dir:screen==='done'?'desc':'asc',...order};
 const saved=readWidths(screen);
 return '<tr>'+screens[screen].map(key=>columnHead(key,screen,saved,order)).join('')+'</tr>';
}
// UI 표준 §5.10: the column filter wears the shared list's search field, rows and action line.
export function columnMenu(label,searchable) {
 return (searchable?`<input class="menu-search" role="combobox" aria-label="${label} 필터 값 찾기" aria-autocomplete="list" aria-expanded="true" aria-controls="column-options">`:'')+`<div id="column-options" role="listbox" aria-label="${label} 필터 값" aria-multiselectable="true"${searchable?'':' tabindex="0"'}></div><div class="menu-actions"><button type="button" class="menu-item" data-column-clear>지우기</button></div>`;
}
export function columnFilter(options,selected,esc,check) {
 return options.map(([key,label,count],i)=>`<div id="column-option-${i}" class="menu-item${count?'':' zero'}" role="option" data-column-value="${esc(key)}" aria-selected="${selected.has(key)}" title="${esc(label)}"><span class="menu-check" aria-hidden="true">${selected.has(key)?check:''}</span><span class="menu-label" data-user>${esc(label)}</span><small>${count}</small></div>`).join('');
}
export function tableFrame(screen, id, rows='', order={}) {
 return `<div class="table-scroll" tabindex="0" role="region" aria-label="${screen==='done'?'작업 이력':'Task'} 표 가로 스크롤"><table${id?` id="${id}"`:''} class="task-table ${screen==='goals'?'goal-board':screen==='done'?'done-table':''}" data-table="${screen}">${tableCols(screen)}<thead>${tableHead(screen,order)}</thead><tbody>${rows}</tbody></table></div>`;
}
function applyWidths(table,values) {
 const screen=table.dataset.table;
 for(const id of screens[screen]) {
  table.querySelector(`col[data-col="${id}"]`).setAttribute('width',values[id]);
  const handle=table.querySelector(`[data-size="${id}"]`);
  if(handle){
   const range=resizeRange(screen,values,id);
   handle.setAttribute('aria-valuenow',Math.round(values[id]));
   handle.setAttribute('aria-valuemin',Math.round(range.low));
   handle.setAttribute('aria-valuemax',Math.round(range.high));
  }
 }
}
// One controller per document; it owns the live gesture, not the rendered handle.
export function bindSizing(root,onEnd) {
 let active=null, suppress=false;
 const area=table=>table.closest('.table-scroll').clientWidth, drawn=new WeakMap();
 function layout() {
  if(active)return;
  for(const table of root.querySelectorAll('[data-table]')) {
   const width=area(table);
   if(drawn.get(table)?.area===width)continue;
   const values=fitWidths(table.dataset.table,width,readWidths(table.dataset.table));
   drawn.set(table,{area:width,values});applyWidths(table,values);
  }
 }
 const observer=new root.defaultView.ResizeObserver(layout);
 observer.observe(root.querySelector('#content-wrap'));
 const handle=event=>event.target.closest?.('.column-size');
 function begin(el,pointer=null,x=0) {
  const table=el.closest('[data-table]'), screen=table.dataset.table, id=el.dataset.size;
  const saved=readWidths(screen), values=drawn.get(table)?.values??fitWidths(screen,area(table),saved);
  const start=el.closest('th').getBoundingClientRect().width, pair=pairOf(screen,id);
  const current={...values,[id]:start};
  const range=resizeRange(screen,current,id), span=current[id]+current[pair];
  active={el,table,screen,id,saved,values,start,pair,span,range,x,pointer,area:area(table),value:start,changed:false};
  table.setAttribute('data-sizing','true');el.focus({preventScroll:true});
 }
 // The pair column gives up exactly what the handle column takes, so the table keeps its total width.
 const sized=(a,value)=>({...a.values,[a.id]:value,[a.pair]:a.span-value});
 function change(value) {
  active.value=Math.max(active.range.low,Math.min(active.range.high,Math.round(value)));
  active.changed=true;
  applyWidths(active.table,sized(active,active.value));
 }
 function finish(save) {
  if(!active)return;
  const a=active;active=null;if(a.pointer!==null)suppress=true;
  if(save && a.changed) {
   try {
    const stored={};
    for(const key of savedOf(a.screen,a.id))stored[key]=key===a.id?a.value:a.span-a.value;
    globalThis.localStorage.setItem(storageKey(a.screen),JSON.stringify({...a.saved,...stored}));
    // Preserve other drawn fixed widths until the area changes, even if preferences were scaled.
    drawn.set(a.table,{area:a.area,values:sized(a,a.value)});
   }catch{drawn.delete(a.table);/* Storage may be disabled; re-read defaults below. */}
  }
  if(!save || !a.changed)drawn.set(a.table,{area:a.area,values:a.values});
  // At the same area, keep confirmed widths or restore the gesture's starting widths.
  // Only an area change (or a failed storage write) fits the stored preferences again.
  if(drawn.get(a.table)?.area===area(a.table))applyWidths(a.table,drawn.get(a.table).values);
  layout();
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
  change(key==='Home'?active.range.low:key==='End'?active.range.high:active.value+(key==='ArrowLeft'?-step:step));
 });
 root.addEventListener('keyup',event=>{
  if(active?.pointer===null && ['ArrowLeft','ArrowRight','Home','End'].includes(event.key))finish(true);
 });
 root.addEventListener('focusout',event=>{if(active?.pointer===null && event.target===active.el)finish(true);});
 return {layout,get active(){return active!==null;},cancel(){finish(false);}};
}
