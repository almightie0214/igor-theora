// Shared table frame: one definition per table, boundary handles between neighbouring columns,
// a three-state head order that can return to the default order, and DOM row order.
export const columns = {
 id:{label:'ID',width:80,min:64}, goal:{label:'Goal',width:240,min:120}, task:{label:'제목',min:200}, stage:{label:'진행',width:240,min:140},
 status:{label:'상태',width:220,min:140}, attempt:{label:'시도',width:80,min:64},
 commit:{label:'Commit',width:140,min:96}, completed:{label:'완료',width:115,min:90}, actions:{label:'동작',width:128,min:128},
 account:{label:'계정',width:240,min:160}, usage:{label:'사용량',min:430}, detail:{label:'상세',width:264,min:140}, accountActions:{label:'동작',width:150,min:150}
};
export const maxWidth=1600;
// cols: 열 순서. room: 남는 폭을 받는 열. saved: 폭을 저장하는 열. sorts: 정렬 머리와 첫 방향.
// key: local 폭의 저장 키 이름. memory:'page'면 폭과 순서를 페이지만 기억한다.
// dom: 그 표의 행을 이 모듈이 정렬한다. board·goals·done은 console.js가 데이터로 정렬한다.
export const tables = {
 board:{name:'board',key:'board',label:'Task',class:'task-table',cols:['id','task','goal','stage','actions'],room:'task',saved:['id','goal','stage','status','actions'],sorts:{id:'asc',task:'asc',goal:'asc'},filters:['goal'],defaultSort:'id'},
 goals:{name:'goals',key:'board',label:'Task',class:'task-table goal-board',cols:['id','task','status','actions'],room:'task',saved:['id','goal','stage','status','actions'],sorts:{id:'asc',task:'asc',status:'asc'},filters:['status'],defaultSort:'id'},
 done:{name:'done',key:'done',label:'작업 이력',class:'task-table done-table',cols:['goal','id','task','attempt','commit','completed'],room:'task',saved:['goal','id','attempt','commit','completed'],sorts:{goal:'asc',task:'asc',attempt:'desc',completed:'desc'},filters:['goal'],defaultSort:'completed'},
 accounts:{name:'accounts',key:'accounts',label:'Provider 계정',class:'provider-table',dom:true,cols:['account','usage','detail','accountActions'],room:'usage',saved:['account','detail','accountActions'],sorts:{account:'asc',usage:'asc',detail:'asc',accountActions:'asc'},filters:[]},
 projects:{name:'projects',key:'projects',label:'프로젝트',class:'project-table',dom:true,cols:['project','path','progress','running','pending','detail'],room:'path',saved:['project','progress','running','pending','detail'],sorts:{project:'asc',path:'asc',progress:'asc',running:'asc',pending:'asc',detail:'asc'},
  columns:{project:{label:'프로젝트',min:96,width:96},path:{label:'경로',min:160,width:160},progress:{label:'진행',min:64,width:64},running:{label:'실행',min:64,width:64},pending:{label:'대기',min:64,width:64},detail:{label:'상세',min:96,width:96}}},
 'project-goals':{name:'project-goals',key:'project-goals',label:'프로젝트 Goal',class:'goal-table',dom:true,cols:['goal','status','progress'],room:'goal',saved:['status','progress'],sorts:{goal:'asc',status:'asc',progress:'asc'},
  columns:{goal:{label:'Goal',min:160,width:160},status:{label:'상태',min:64,width:64},progress:{label:'진행',min:64,width:64}}},
 'jev-usage':{name:'jev-usage',key:'jev-usage',label:'Jev 사용량',class:'usage-table',dom:true,cols:['period','requests','input','output','cost'],room:'period',saved:['requests','input','output','cost'],sorts:{period:'asc',requests:'asc',input:'asc',output:'asc',cost:'asc'},
  columns:{period:{label:'기간',min:160,width:160},requests:{label:'요청',min:64,width:64},input:{label:'입력',min:64,width:64},output:{label:'출력',min:64,width:64},cost:{label:'비용 (추정)',min:64,width:64}}},
 overview:{name:'overview',key:'overview',label:'Task 개요',class:'task-brief',dom:true,cols:['item','content'],room:'content',saved:['item'],sorts:{item:'asc',content:'asc'},
  columns:{item:{label:'항목',min:96,width:96},content:{label:'내용',min:160,width:160}}},
 runs:{name:'runs',key:'runs',label:'run 이력',class:'detail-table',dom:true,cols:['id','attempt','round','stage','status','failure','started','finished','uncached','output'],room:'failure',saved:['id','attempt','round','stage','status','started','finished','uncached','output'],sorts:{id:'asc',attempt:'asc',round:'asc',stage:'asc',status:'asc',failure:'asc',started:'asc',finished:'asc',uncached:'asc',output:'asc'},
  columns:{id:{label:'id',min:64,width:64},attempt:{label:'시도',min:64,width:64},round:{label:'검토 회차',min:64,width:64},stage:{label:'단계',min:64,width:64},status:{label:'상태',min:64,width:64},failure:{label:'실패',min:160,width:160},started:{label:'시작',min:96,width:96},finished:{label:'종료',min:96,width:96},uncached:{label:'uncached 입력',min:64,width:64},output:{label:'출력',min:64,width:64}}},
 'compare-list':{name:'compare-list',key:'compare-list',label:'비교 목록',class:'detail-table',dom:true,cols:['compare','arms','pairs','progress','result'],room:'arms',saved:['compare','pairs','progress','result'],sorts:{compare:'asc',arms:'asc',pairs:'asc',progress:'asc',result:'asc'},
  columns:{compare:{label:'비교',min:96,width:96},arms:{label:'arm',min:160,width:160},pairs:{label:'쌍',min:64,width:64},progress:{label:'진행',min:64,width:64},result:{label:'결과',min:96,width:96}}},
 'compare-summary':{name:'compare-summary',key:'compare-summary',label:'비교 arm 요약',class:'detail-table',dom:true,cols:['arm','n','passed','r1','rounds','uncached','output','wall','findings'],room:'arm',saved:['n','passed','r1','rounds','uncached','output','wall','findings'],sorts:{arm:'asc',n:'asc',passed:'asc',r1:'asc',rounds:'asc',uncached:'asc',output:'asc',wall:'asc',findings:'asc'},
  columns:{arm:{label:'arm',min:160,width:160},n:{label:'시도',min:64,width:64},passed:{label:'passed',min:64,width:64},r1:{label:'r1 PASS',min:64,width:64},rounds:{label:'라운드 평균',min:64,width:64},uncached:{label:'impl uncached',min:64,width:64},output:{label:'impl output',min:64,width:64},wall:{label:'wall 평균',min:64,width:64},findings:{label:'findings',min:64,width:64}}},
 budget:{name:'budget',key:'budget',label:'코드 예산',class:'settings-table budget-table',dom:true,cols:['item','limit','measured','rate'],room:'item',saved:['limit','measured','rate'],sorts:{item:'asc',limit:'asc',measured:'asc',rate:'asc'},
  columns:{item:{label:'항목',min:160,width:160},limit:{label:'상한',min:64,width:64},measured:{label:'측정',min:64,width:64},rate:{label:'사용률',min:64,width:64}}},
 mcp:{name:'mcp',key:'mcp',label:'MCP',class:'settings-table mcp-table',dom:true,cols:['name','kind','status','tools','actions'],room:'name',saved:['kind','status','tools','actions'],sorts:{name:'asc',kind:'asc',status:'asc',tools:'asc',actions:'asc'},
  columns:{name:{label:'이름',min:160,width:160},kind:{label:'종류 · 자격',min:96,width:96},status:{label:'상태',min:64,width:64},tools:{label:'허용 도구 수',min:64,width:64},actions:{label:'동작',min:96,width:96}}},
 rules:{name:'rules',key:'rules',label:'허락 규칙',class:'settings-table mcp-table',dom:true,cols:['target','outside','action','delete'],room:'target',saved:['outside','action','delete'],sorts:{target:'asc',outside:'asc',action:'asc',delete:'asc'},
  columns:{target:{label:'이럴 때',min:160,width:160},outside:{label:'실행 방식',min:96,width:96},action:{label:'어떻게',min:96,width:96},delete:{label:'삭제',min:96,width:96}}},
 models:{name:'models',key:'models',label:'사용 모델',class:'settings-table model-table',dom:true,cols:['shown','model','window','efforts','fast','roles'],room:'model',saved:['shown','window','efforts','fast','roles'],sorts:{shown:'asc',model:'asc',window:'asc',efforts:'asc',fast:'asc',roles:'asc'},
  columns:{shown:{label:'사용',min:48,width:48},model:{label:'모델',min:160,width:240},window:{label:'창',min:96,width:96},efforts:{label:'강도',min:120,width:140},fast:{label:'Fast',min:56,width:56},roles:{label:'쓰는 역할',min:120,width:140}}},
 roles:{name:'roles',key:'roles',label:'역할',class:'settings-table role-table',dom:true,cols:['order','model','provider','window','efforts','fast','state'],room:'model',saved:['order','window','efforts','fast','state'],sorts:{order:'asc',model:'asc',provider:'asc',window:'asc',efforts:'asc',fast:'asc',state:'asc'},
  columns:{order:{label:'순서',min:48,width:48},model:{label:'모델',min:160,width:240},provider:{label:'provider',min:96,width:96},window:{label:'창',min:96,width:96},efforts:{label:'강도',min:140,width:160},fast:{label:'Fast',min:56,width:56},state:{label:'상태',min:120,width:140}}},
 'design-tasks':{name:'design-tasks',key:'design-tasks',label:'설계 초안 Task',class:'text-table',dom:true,cols:['id','title','deps','touches'],room:'title',saved:['id','deps','touches'],sorts:{id:'asc',title:'asc',deps:'asc',touches:'asc'},
  columns:{id:{label:'id',min:64,width:64},title:{label:'제목',min:160,width:160},deps:{label:'deps',min:96,width:96},touches:{label:'touches',min:96,width:96}}},
 'theme-sample':{name:'theme-sample',key:'theme-sample',label:'테마 샘플',class:'text-table',dom:true,cols:['task','status'],room:'task',saved:['status'],sorts:{task:'asc',status:'asc'},
  columns:{task:{label:'작업',min:160,width:160},status:{label:'상태',min:96,width:96}}}
};
const arrows=new Map(),defs=new Map(),pageValues=new Map(),orders=new Map(),drawn=new WeakMap(),measureds=new WeakMap();
// A fixed column starts at its content width, never wider than this cap.
const fitMax=320;
// A table whose columns change keeps its widths on this page only.
const pageStorage={getItem:key=>pageValues.get(key)??null,setItem:(key,value)=>pageValues.set(key,String(value))};
// A table whose columns change registers under its configuration key. A bare name also has to
// find it, because the console asks by name whether the frame owns a head click
// (`T.tableDef(table.dataset.table)?.dom`, console.js); without that a Markdown head click
// falls through to the server-side Task and done sorts and rewrites the address. Every
// configuration of one name answers alike, so which one answers does not matter.
export const tableDef=table=>typeof table==='string'?tables[table]??defs.get(table)??[...defs.values()].find(def=>def.name===table):table;
const definitionOf=table=>table.dataset.tableKey?defs.get(table.dataset.tableKey):tables[table.dataset.table];
const columnOf=(def,key)=>def.columns?.[key]??columns[key];
const firstDir=(def,key)=>def.sorts?.[key]==='desc'?'desc':'asc';
// A column whose head carries Markdown markup shows that HTML; label stays the escaped text
// that seeds the key and the attributes.
const headOf=column=>column.head??column.label;
export const tableKey=def=>def.name+'|'+def.cols.map(encodeURIComponent).join(',')+(def.name==='markdown'?'|'+def.cols.map(key=>encodeURIComponent(columnOf(def,key).label)).join(','):'');
export const columnCount=table=>tableDef(table).cols.length;
export const storageKey=table=>{const def=tableDef(table);return def.memory==='page'?tableKey(def):'theora.table.'+def.key;};
export function readWidths(table,storage) {
 const def=tableDef(table);
 try {
  storage??=def.memory==='page'?pageStorage:globalThis.localStorage;
  const data=JSON.parse(storage.getItem(storageKey(def))), result={};
  if(!data || typeof data!=='object' || Array.isArray(data))return result;
  for(const key of def.saved) {
   const value=data[key], column=columnOf(def,key);
   if(column && typeof value==='number' && Number.isFinite(value) && value>=column.min && value<=maxWidth)result[key]=value;
  }
  return result;
 }catch{return {};}
}
// The range a handle may move in: both columns stay above their minimum, a stored column below its cap.
function resizeRange(def,values,key) {
 const pair=def.cols[def.cols.indexOf(key)+1], span=values[key]+values[pair];
 const low=Math.max(columnOf(def,key).min, def.saved.includes(pair) ? span-maxWidth : -Infinity);
 const high=Math.min(def.saved.includes(key) ? maxWidth : Infinity, span-columnOf(def,pair).min);
 return {low, high:Math.max(low,high)};
}
// A column without a stored width starts at its measured content, kept between its minimum and
// the cap; an unmeasurable row falls back to the definition's width.
function startWidth(column,measured) {
 return Number.isFinite(measured) && measured>0 ? Math.min(fitMax,Math.max(column.min,measured)) : column.width??column.min;
}
// Stored preferences never change when a narrower area scales the fixed columns.
export function fitWidths(table,area,saved={},content={}) {
 const def=tableDef(table), room=def.room, roomMin=columnOf(def,room).min;
 const ids=def.cols.filter(key=>key!==room);
 const space=Math.max(ids.reduce((n,key)=>n+columnOf(def,key).min,0),area-roomMin);
 const desired=Object.fromEntries(ids.map(key=>[key,saved[key]??startWidth(columnOf(def,key),content[key])]));
 const sum=scale=>ids.reduce((n,key)=>n+Math.max(columnOf(def,key).min,desired[key]*scale),0);
 let low=0,high=1;
 if(sum(1)>space)for(let n=0;n<40;n++){const mid=(low+high)/2;if(sum(mid)>space)high=mid;else low=mid;}
 else low=1;
 const values=Object.fromEntries(ids.map(key=>[key,Math.max(columnOf(def,key).min,desired[key]*low)]));
 values[room]=Math.max(roomMin,area-Object.values(values).reduce((n,v)=>n+v,0));
 return values;
}
// The default state shows the default column's direction; a chosen column owns the mark alone.
function sortMark(def,order,key) {
 if(order?.sort===key)return order.dir==='desc'?'descending':'ascending';
 if(order?.sort)return 'none';
 return def.defaultSort===key?(firstDir(def,key)==='desc'?'descending':'ascending'):'none';
}
function sizeHandle(key,def,value) {
 if(def.cols.indexOf(key)===def.cols.length-1)return '';
 const column=columnOf(def,key);
 return `<span class="column-size" data-size="${key}" role="separator" tabindex="0" aria-orientation="vertical" aria-label="${column.label} 열 너비" aria-valuemin="${column.min}" aria-valuemax="${maxWidth}" aria-valuenow="${value}" title="드래그 또는 왼쪽/오른쪽 키 (Shift: 50px), Home/End. Esc: 취소"></span>`;
}
function columnHead(key,def,saved,order) {
 const sortable=!!def.sorts?.[key], mark=sortMark(def,order,key), count=order?.filters?.[key]?.size||0;
 const column=columnOf(def,key);
 // Only the label span clips inside the column; the chevron keeps its own place and the button's
 // title carries the whole head text. The chevron follows the mark, so the default column keeps
 // its direction indicator.
 const text=`<span class="column-label">${headOf(column)}</span>`;
 const label=sortable?`<button class="column-sort" data-sort="${key}" title="${column.label}">${text}${mark==='none'?'':`<span class="chevron ${mark==='ascending'?'up':''}">${order.arrow||''}</span>`}</button>`:text;
 const filter=def.filters?.includes(key)?`<button class="icon-btn column-filter" data-column-filter="${key}" aria-label="${column.label} 필터${count?` · ${count}개 선택`:''}" aria-haspopup="listbox" aria-expanded="false" aria-pressed="${!!count}">${order?.filterIcon||''}</button>`:'';
 return `<th scope="col" data-col="${key}"${sortable?` aria-sort="${mark}"`:''}>${label}${filter}${sizeHandle(key,def,saved[key]??column.width??column.min)}</th>`;
}
export function tableCols(table) {
 const def=tableDef(table), saved=readWidths(def);
 return `<colgroup>${def.cols.map(key=>`<col data-col="${key}"${key===def.room?'':` width="${saved[key]??columnOf(def,key).width??columnOf(def,key).min}"`}>`).join('')}</colgroup>`;
}
export function tableHead(table,order={}) {
 const def=tableDef(table), saved=readWidths(def);
 return '<tr>'+def.cols.map(key=>columnHead(key,def,saved,order)).join('')+'</tr>';
}
// UI 표준 §5.10: the column filter wears the shared list's search field, rows and action line.
export function columnMenu(label,searchable) {
 return (searchable?`<input class="menu-search" role="combobox" aria-label="${label} 필터 값 찾기" aria-autocomplete="list" aria-expanded="true" aria-controls="column-options">`:'')+`<div id="column-options" role="listbox" aria-label="${label} 필터 값" aria-multiselectable="true"${searchable?'':' tabindex="0"'}></div><div class="menu-actions"><button type="button" class="menu-item" data-column-clear>지우기</button></div>`;
}
export function columnFilter(options,selected,esc,check) {
 return options.map(([key,label,count],i)=>`<div id="column-option-${i}" class="menu-item${count?'':' zero'}" role="option" data-column-value="${esc(key)}" aria-selected="${selected.has(key)}" title="${esc(label)}"><span class="menu-check" aria-hidden="true">${selected.has(key)?check:''}</span><span class="menu-label" data-user>${esc(label)}</span><small>${count}</small></div>`).join('');
}
export function tableFrame(table,id,rows='',order={}) {
 const def=tableDef(table), key=tableKey(def);
 defs.set(key,def);
 if(order.arrow)arrows.set(key,order.arrow);
 return `<div class="table-scroll" tabindex="0" role="region" aria-label="${def.label} 표 가로 스크롤"><table${id?` id="${id}"`:''} class="${def.class}" data-table="${def.name}" data-table-key="${key}">${tableCols(def)}<thead>${tableHead(def,order)}</thead><tbody>${rows}</tbody></table></div>`;
}
// The default state, then the column's first direction, then the opposite, then the default order.
export function nextOrder(order={},key,table) {
 const def=tableDef(table), first=firstDir(def,key);
 if(order.sort!==key)return {...order,sort:key,dir:first};
 return order.dir===first?{...order,sort:key,dir:first==='asc'?'desc':'asc'}:{...order,sort:'',dir:''};
}
const orderOf=def=>orders.get(tableKey(def))??{sort:'',dir:''};
// Nothing is stored, so a reset returns every table to the order it was drawn in and its default mark.
export function resetOrders(root=globalThis.document) {
 orders.clear();
 for(const table of root?.querySelectorAll('[data-table]')??[])applyOrder(table);
}
const tagOf=node=>String(node.tagName||node.tag||'').toLowerCase();
const isRow=node=>tagOf(node)==='tr';
const drawnOf=row=>{const raw=row.getAttribute('data-drawn');return raw==null?NaN:Number(raw);};
const spanOf=cell=>Number((cell.getAttribute&&cell.getAttribute('colspan'))||cell.colSpan||1);
function bodySections(table){const bodies=[...table.querySelectorAll('tbody')];return bodies.length?bodies:[table];}
function allRows(table){return bodySections(table).flatMap(body=>[...body.children].filter(isRow));}
// The order a table arrived in is its default order, kept on the row itself.
function markDrawn(table) {
 const rows=allRows(table);
 let next=rows.reduce((n,row)=>Number.isFinite(drawnOf(row))?Math.max(n,drawnOf(row)+1):n,0);
 for(const row of rows)if(!Number.isFinite(drawnOf(row)))row.setAttribute('data-drawn',String(next++));
}
function cellValue(row,key) {
 const cell=row.querySelector(`[data-col="${key}"]`);
 if(!cell)return '';
 const value=cell.getAttribute('data-sort-value');
 return value??cell.textContent;
}
// Two finite numbers compare as numbers; anything else as Korean text.
function compareValues(left,right) {
 const a=String(left??'').trim(), b=String(right??'').trim(), x=Number(a), y=Number(b);
 if(a!=='' && b!=='' && Number.isFinite(x) && Number.isFinite(y))return x-y;
 return a.localeCompare(b,'ko',{numeric:true});
}
// Equal values keep the drawn order, which is also the whole order of the default state.
function sortRun(run,order) {
 const rows=[...run];
 return rows.sort((a,b)=>{
  const value=order?.sort?compareValues(cellValue(a,order.sort),cellValue(b,order.sort)):0;
  return (order?.dir==='desc'?-value:value)||drawnOf(a)-drawnOf(b);
 });
}
const documentOf=table=>table.ownerDocument??globalThis.document;
const bodyOf=doc=>doc?.body??null;
// The control a reader is on inside this table, if any: moving its row drops that focus.
function focusedIn(table) {
 const doc=documentOf(table), active=doc?.activeElement;
 if(!active || active===bodyOf(doc) || active===table)return null;
 return table.contains?.(active)&&typeof active.focus==='function'?active:null;
}
// A row keeps its place when its single cell actually spans the table (a group, empty or
// error row). A single-column table's ordinary rows also hold one cell, so only an explicit
// span marks a fixed row.
function sortRows(table,def,order) {
 const fixed=row=>{const cells=[...row.children];return cells.length===1 && spanOf(cells[0])>1 && spanOf(cells[0])>=def.cols.length;};
 const focused=focusedIn(table);
 let moved=false;
 for(const body of bodySections(table)) {
  const out=[];let run=[];
  const flush=()=>{out.push(...sortRun(run,order));run=[];};
  for(const node of [...body.children]) {
   if(tagOf(node)==='#text')continue;
   if(isRow(node)&&!fixed(node))run.push(node);
   else {flush();out.push(node);}
  }
  flush();
  const kids=[...body.children].filter(node=>tagOf(node)!=='#text');
  // Rows already standing in this order stay untouched, so a cell-only update that keeps the
  // order leaves the nodes, their selection and their focus alone.
  if(out.length===kids.length && out.every((node,index)=>kids[index]===node))continue;
  for(const node of out)body.append(node);
  moved=true;
 }
 // A moved row was taken out and put back, which drops the focus of what it held; the control
 // that survived the update takes it back.
 if(moved && focused && focused.isConnected!==false && documentOf(table)?.activeElement!==focused)focused.focus({preventScroll:true});
}
// A table whose cells change in place asks for this after writing them; a new table gets it once.
export function applyOrder(table) {
 if(!table || tagOf(table)!=='table' || table.isConnected===false)return;
 const def=definitionOf(table);
 if(!def?.dom)return;
 markDrawn(table);
 sortRows(table,def,orderOf(def));
 drawHead(table,def,orderOf(def));
}
function applyWidths(table,values) {
 const def=definitionOf(table);
 if(!def)return;
 for(const key of def.cols) {
  table.querySelector(`col[data-col="${key}"]`)?.setAttribute('width',values[key]);
  const handle=table.querySelector(`[data-size="${key}"]`);
  if(handle){
   const range=resizeRange(def,values,key);
   handle.setAttribute('aria-valuenow',Math.round(values[key]));
   handle.setAttribute('aria-valuemin',Math.round(range.low));
   handle.setAttribute('aria-valuemax',Math.round(range.high));
  }
 }
}
// Only the head marks change on a click: the live buttons and handles keep their focus and values.
function drawHead(table,def,order,focus=null) {
 for(const head of table.querySelectorAll('th[aria-sort]')) {
  const column=head.dataset.col, mark=sortMark(def,order,column);
  head.setAttribute('aria-sort',mark);
  const button=head.querySelector('[data-sort]');
  if(!button)continue;
  const chevron=mark==='none'?'':`<span class="chevron ${mark==='ascending'?'up':''}">${arrows.get(tableKey(def))||''}</span>`;
  button.innerHTML=`<span class="column-label">${headOf(columnOf(def,column))}</span>`+chevron;
 }
 if(focus)table.querySelector(`[data-sort="${focus}"]`)?.focus({preventScroll:true});
}
const areaOf=table=>{const box=table.closest?.('.table-scroll');return Number(box?.clientWidth)||0;};
// The first fit reads each head's content width with the table in automatic layout, then puts the
// frame back as it was. The numbers stay on that table DOM: an area change reuses them and only a
// new DOM measures again.
function measureContent(table) {
 const cols=[...(table.querySelectorAll?.('col')??[])], heads=[...(table.querySelector?.('thead')?.querySelectorAll('th[data-col]')??[])];
 if(!heads.length)return {};
 const style=table.style??{}, kept=cols.map(col=>col.getAttribute('width'));
 const start={tableLayout:style.tableLayout,width:style.width,minWidth:style.minWidth};
 style.tableLayout='auto';style.width='max-content';style.minWidth='0';
 for(const col of cols)col.removeAttribute('width');
 const content={};
 for(const head of heads){const width=Number(head.getBoundingClientRect?.()?.width);if(width>0)content[head.dataset.col]=Math.round(width);}
 style.tableLayout=start.tableLayout??'';style.width=start.width??'';style.minWidth=start.minWidth??'';
 for(const [at,col] of cols.entries())if(kept[at]!=null)col.setAttribute('width',kept[at]);
 return content;
}
// One controller per document; it owns the live gesture, not the rendered handle.
export function bindSizing(root,onEnd) {
 let active=null,suppress=false;
 const seen=new WeakSet(),watched=new Set(),view=root.defaultView??globalThis;
 function fit(table) {
  const def=definitionOf(table), width=areaOf(table);
  if(!def || !(width>0))return;
  let content=measureds.get(table);
  if(!content){content=measureContent(table);measureds.set(table,content);}
  const values=fitWidths(def,width,readWidths(def),content);
  drawn.set(table,{area:width,values});applyWidths(table,values);
 }
 function layout() {
  if(active)return;
  for(const table of root.querySelectorAll('[data-table]'))if(drawn.get(table)?.area!==areaOf(table))fit(table);
 }
 const Resize=view.ResizeObserver??globalThis.ResizeObserver;
 const resize=Resize?new Resize(()=>layout()):null;
 const content=root.querySelector?.('#content-wrap');
 if(content&&resize)resize.observe(content);
 // A table drawn outside the shared layout is ordered, fitted and watched when it first appears.
 function adopt() {
  const boxes=new Set();
  for(const table of root.querySelectorAll('[data-table]')) {
   if(!definitionOf(table))continue;
   const box=table.closest?.('.table-scroll');
   if(box)boxes.add(box);
   if(active || seen.has(table))continue;
   seen.add(table);
   applyOrder(table);fit(table);
  }
  if(!resize)return;
  for(const box of watched)if(!boxes.has(box)){resize.unobserve(box);watched.delete(box);}
  for(const box of boxes)if(!watched.has(box)){watched.add(box);resize.observe(box);}
 }
 const Watch=view.MutationObserver??globalThis.MutationObserver;
 if(Watch&&root.querySelectorAll)new Watch(adopt).observe(root.body??root,{subtree:true,childList:true});
 const handle=event=>event.target.closest?.('.column-size');
 const pairOf=(def,key)=>def.cols[def.cols.indexOf(key)+1];
 const savedOf=(def,key)=>[key,pairOf(def,key)].filter(pair=>pair&&def.saved.includes(pair));
 function begin(el,pointer=null,x=0) {
  const table=el.closest('[data-table]'), def=definitionOf(table), key=el.dataset.size;
  const saved=readWidths(def), values=drawn.get(table)?.values??fitWidths(def,areaOf(table),saved,measureds.get(table));
  const start=el.closest('th').getBoundingClientRect().width, pair=pairOf(def,key);
  const current={...values,[key]:start};
  const range=resizeRange(def,current,key), span=current[key]+current[pair];
  active={el,table,def,key,saved,values,start,pair,span,range,x,pointer,area:areaOf(table),value:start,changed:false};
  table.setAttribute('data-sizing','true');el.focus({preventScroll:true});
 }
 // The pair column gives up exactly what the handle column takes, so the table keeps its total width.
 const sized=(a,value)=>({...a.values,[a.key]:value,[a.pair]:a.span-value});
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
    for(const key of savedOf(a.def,a.key))stored[key]=key===a.key?a.value:a.span-a.value;
    (a.def.memory==='page'?pageStorage:globalThis.localStorage).setItem(storageKey(a.def),JSON.stringify({...a.saved,...stored}));
    // Preserve other drawn fixed widths until the area changes, even if preferences were scaled.
    drawn.set(a.table,{area:a.area,values:sized(a,a.value)});
   }catch{drawn.delete(a.table);/* Storage may be disabled; re-read defaults below. */}
  }
  if(!save || !a.changed)drawn.set(a.table,{area:a.area,values:a.values});
  // At the same area, keep confirmed widths or restore the gesture's starting widths.
  // Only an area change (or a failed storage write) fits the stored preferences again.
  if(drawn.get(a.table)?.area===areaOf(a.table))applyWidths(a.table,drawn.get(a.table).values);
  adopt();layout();
  a.table.removeAttribute('data-sizing');
  if(a.pointer!==null && a.el.hasPointerCapture(a.pointer))a.el.releasePointerCapture(a.pointer);
  if(onEnd)onEnd();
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
 root.addEventListener('pointerdown',event=>{if(!handle(event))suppress=false;},true);
 root.addEventListener('click',event=>{
  // A captured drag can end over a task row; consume that click, not the next gesture.
  if(handle(event)||suppress){suppress=false;event.preventDefault();event.stopImmediatePropagation?.();return;}
  // A head may show inline markup that carries its own action; that element keeps it.
  if(event.target.closest?.('a[href]')?.closest?.('[data-sort]'))return;
  const sort=event.target.closest?.('[data-sort]'), table=sort?.closest?.('[data-table]'), def=table&&definitionOf(table);
  if(!def?.dom)return;
  const order=nextOrder(orderOf(def),sort.dataset.sort,def);
  orders.set(tableKey(def),order);
  markDrawn(table);sortRows(table,def,order);drawHead(table,def,order,sort.dataset.sort);
  event.preventDefault();event.stopPropagation?.();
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
