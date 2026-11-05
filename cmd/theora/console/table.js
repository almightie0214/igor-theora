import {t,langCode} from '/static/lang.js';
export const columns = {
 id:{label:'ID',width:80,min:64}, goal:{label:'Goal',width:240,min:120}, task:{label:t('제목'),min:200}, stage:{label:t('진행'),width:240,min:140},
 status:{label:t('상태'),width:220,min:140}, attempt:{label:t('시도'),width:80,min:64},
 commit:{label:'Commit',width:140,min:96}, completed:{label:t('완료'),width:115,min:90}, actions:{label:t('동작'),width:68,min:68},
 // 210 = cell padding 20 + touch handle 44 + name target 44 + gaps 8 + longest label (ja, 7×12) 84 + badge dot/gap 10; phone padding is smaller.
 account:{label:t('계정'),width:240,min:210}, usage:{label:t('사용량'),min:430}, detail:{label:t('상세'),width:264,min:140}, accountActions:{label:t('동작'),width:150,min:150}
};
const compareTable=(name,label,fields,room='arm')=>({name,key:name,label,class:'detail-table',dom:true,cols:fields.map(([key])=>key),room,saved:fields.map(([key])=>key).filter(key=>key!==room),sorts:Object.fromEntries(fields.map(([key])=>[key,'asc'])),columns:Object.fromEntries(fields.map(([key,label])=>[key,{label,min:key===room?160:64,width:key===room?160:96}]))});
export const tables = {
 decisions:{name:'decisions',key:'decisions',label:t('결정'),class:'task-table decision-table',cols:['seq','goal','task','situation','choice','verdict','at'],room:'situation',saved:['seq','goal','task','choice','verdict','at'],sorts:{seq:'asc',goal:'asc',task:'asc',situation:'asc',choice:'asc',verdict:'asc',at:'desc'},
  columns:{seq:{label:t('D번호'),min:64,width:96},goal:{label:'Goal',min:96,width:160},task:{label:'Task',min:96,width:160},situation:{label:t('상황'),min:200},choice:{label:t('고른 것'),min:96,width:160},verdict:{label:t('판정'),min:96,width:96},at:{label:t('시각'),min:96,width:115}}},
 board:{name:'board',key:'board',label:'Task',class:'task-table',cols:['goal','task','stage','actions'],room:'task',saved:['id','goal','stage','status'],sorts:{goal:'asc',task:'asc'},filters:['goal'],defaultSort:'goal',columns:{task:{...columns.task,label:'Task'}}},
 goals:{name:'goals',key:'board',label:'Task',class:'task-table goal-board',cols:['id','task','status','actions'],room:'task',saved:['id','goal','stage','status'],sorts:{id:'asc',task:'asc',status:'asc'},filters:['status']},
 done:{name:'done',key:'done',label:t('작업 이력'),class:'task-table done-table',cols:['goal','id','task','attempt','commit','completed'],room:'task',saved:['goal','id','attempt','commit','completed'],sorts:{goal:'asc',task:'asc',attempt:'desc',completed:'desc'},filters:['goal'],defaultSort:'completed'},
 'done-goals':{name:'done',key:'done-goals',label:t('작업 이력'),class:'task-table done-table',cols:['goal','task','attempt','commit','completed'],room:'task',saved:['goal','attempt','commit','completed'],sorts:{goal:'asc',task:'asc',attempt:'desc',completed:'desc'},filters:['goal'],defaultSort:'completed',columns:{goal:{...columns.id}}},
 accounts:{name:'accounts',key:'accounts',label:t('Provider 계정'),class:'provider-table',dom:true,cols:['account','usage','detail','accountActions'],room:'usage',saved:['account','detail','accountActions'],sorts:{account:'asc',usage:'asc',detail:'asc',accountActions:'asc'},filters:[]},
 projects:{name:'projects',key:'projects',label:t('프로젝트'),class:'project-table',dom:true,cols:['project','path','progress','engine','running','pending','detail'],room:'path',saved:['project','progress','engine','running','pending','detail'],sorts:{project:'asc',path:'asc',progress:'asc',engine:'asc',running:'asc',pending:'asc',detail:'asc'},
  columns:{project:{label:t('프로젝트'),min:96,width:96},path:{label:t('경로'),min:160,width:160},progress:{label:t('진행'),min:64,width:64},engine:{label:t('엔진'),min:128,width:160},running:{label:t('실행'),min:64,width:64},pending:{label:t('대기'),min:64,width:64},detail:{label:t('상세'),min:96,width:96}}},
 'project-goals':{name:'project-goals',key:'project-goals',label:t('프로젝트 Goal'),class:'goal-table',dom:true,cols:['goal','status','progress'],room:'goal',saved:['status','progress'],sorts:{goal:'asc',status:'asc',progress:'asc'},
  columns:{goal:{label:'Goal',min:160,width:160},status:{label:t('상태'),min:64,width:64},progress:{label:t('진행'),min:64,width:64}}},
 'jev-usage':{name:'jev-usage',key:'jev-usage',orderScope:'page',label:t('Jev 사용량'),class:'usage-table',dom:true,cols:['period','requests','input','output','cost'],room:'period',saved:['requests','input','output','cost'],sorts:{period:'asc',requests:'asc',input:'asc',output:'asc',cost:'asc'},
  columns:{period:{label:t('기간'),min:160,width:160},requests:{label:t('요청'),min:64,width:64},input:{label:t('입력'),min:64,width:64},output:{label:t('출력'),min:64,width:64},cost:{label:t('비용 (추정)'),min:64,width:64}}},
 overview:{name:'overview',key:'overview',label:t('Task 개요'),class:'task-brief',dom:true,cols:['item','content'],room:'content',saved:['item'],sorts:{item:'asc',content:'asc'},
  columns:{item:{label:t('항목'),min:96,width:96},content:{label:t('내용'),min:160,width:160}}},
 runs:{name:'runs',key:'runs',label:t('run 이력'),class:'detail-table',dom:true,cols:['id','attempt','round','stage','status','failure','started','finished','uncached','output'],room:'failure',saved:['id','attempt','round','stage','status','started','finished','uncached','output'],sorts:{id:'asc',attempt:'asc',round:'asc',stage:'asc',status:'asc',failure:'asc',started:'asc',finished:'asc',uncached:'asc',output:'asc'},
  columns:{id:{label:'id',min:64,width:64},attempt:{label:t('시도'),min:64,width:64},round:{label:t('검토 회차'),min:64,width:64},stage:{label:t('단계'),min:64,width:64},status:{label:t('상태'),min:64,width:64},failure:{label:t('실패'),min:160,width:160},started:{label:t('시작'),min:96,width:96},finished:{label:t('종료'),min:96,width:96},uncached:{label:t('uncached 입력'),min:64,width:64},output:{label:t('출력'),min:64,width:64}}},
 'compare-list':{name:'compare-list',key:'compare-list',label:t('비교 목록'),class:'detail-table',dom:true,cols:['compare','arms','pairs','progress','result'],room:'arms',saved:['compare','pairs','progress','result'],sorts:{compare:'asc',arms:'asc',pairs:'asc',progress:'asc',result:'asc'},
  columns:{compare:{label:t('비교'),min:96,width:96},arms:{label:'arm',min:160,width:160},pairs:{label:t('쌍'),min:64,width:64},progress:{label:t('진행'),min:64,width:64},result:{label:t('결과'),min:96,width:96}}},
 'compare-arms':compareTable('compare-arms',t('arm 구성'),[['arm','arm'],['implement',t('구현')],['reviewer',t('리뷰어')],['without',t('뺀 도구')],['contracts',t('계약')]]),
 'compare-summary':compareTable('compare-summary',t('비교 arm 요약'),[['arm','arm'],['n',t('시도')],['passed','passed'],['grade_passed',t('심판 pass')],['grade_blocking',t('심판 blocking')],['r1_passed','r1 PASS'],['rounds_mean',t('라운드 평균')],['questions',t('질문')],['outcomes',t('실패 종류')],['findings','findings'],['cause',t('원인 미해결')]]),
 'compare-cost':compareTable('compare-cost',t('비용 · 시간'),[['arm','arm'],['implement_uncached','impl uncached'],['implement_output','impl output'],['review_uncached','review uncached'],['review_output','review output'],['other_uncached','other uncached'],['other_output','other output'],['cache_rate',t('캐시 히트')],['implement_mean_min',t('구현 평균')],['review_mean_min',t('리뷰 평균')],['gate_mean_min',t('gate 평균')],['wall_mean_min',t('wall 평균')],['lanes','lane'],['lines_median',t('변경 줄 중앙값')],['grade_uncached',t('심판 uncached')],['grade_output',t('심판 output')]]),
 'compare-paired':compareTable('compare-paired',t('쌍 비교'),[['arm','arm'],['n',t('쌍')],['better',t('우세')],['equal',t('같음')],['worse',t('열세')],['rounds_delta',t('round 차')],['wall_delta',t('wall 차')],['tokens_delta',t('토큰 차')],['token_ratio',t('토큰 비율')]]),
 'compare-pairs':{...compareTable('compare-pairs',t('비교 쌍 결과'),[['pair',t('쌍')],['task','Task']],'task'),memory:'page'},
 cache:{name:'cache',key:'cache',label:t('프롬프트 캐시'),class:'settings-table cache-table',dom:true,cols:['model','effect','breaks','reinput','reasons'],room:'model',saved:['effect','breaks','reinput','reasons'],sorts:{model:'asc',effect:'asc',breaks:'asc',reinput:'asc',reasons:'asc'},
  columns:{model:{label:t('모델'),min:160,width:240},effect:{label:t('효과'),min:96,width:96},breaks:{label:t('끊김'),min:64,width:64},reinput:{label:t('평균 재입력'),min:96,width:96},reasons:{label:t('원인'),min:160,width:240}}},
 mcp:{name:'mcp',key:'mcp',label:'MCP',class:'settings-table mcp-table',dom:true,cols:['name','kind','status','tools','actions'],room:'name',saved:['kind','status','tools','actions'],sorts:{name:'asc',kind:'asc',status:'asc',tools:'asc',actions:'asc'},
  columns:{name:{label:t('이름'),min:160,width:160},kind:{label:t('종류 · 자격'),min:96,width:96},status:{label:t('상태'),min:64,width:64},tools:{label:t('허용 도구 수'),min:64,width:64},actions:{label:t('동작'),min:96,width:96}}},
 rules:{name:'rules',key:'rules',label:t('허락 규칙'),class:'settings-table mcp-table',dom:true,cols:['target','outside','action','delete'],room:'target',saved:['outside','action','delete'],sorts:{target:'asc',outside:'asc',action:'asc',delete:'asc'},
  columns:{target:{label:t('이럴 때'),min:160,width:160},outside:{label:t('실행 방식'),min:96,width:96},action:{label:t('어떻게'),min:96,width:96},delete:{label:t('삭제'),min:96,width:96}}},
 models:{name:'models',key:'models',label:t('사용 모델'),class:'settings-table model-table',dom:true,cols:['shown','model','window','efforts','fast','roles'],room:'model',saved:['shown','window','efforts','fast','roles'],sorts:{shown:'asc',model:'asc',window:'asc',efforts:'asc',fast:'asc',roles:'asc'},
  columns:{shown:{label:t('사용'),min:48,width:48},model:{label:t('모델'),min:160,width:240},window:{label:t('창'),min:96,width:96},efforts:{label:t('강도'),min:120,width:140},fast:{label:'Fast',min:56,width:56},roles:{label:t('쓰는 역할'),min:120,width:140}}},
 roles:{name:'roles',key:'roles',label:t('역할'),class:'settings-table role-table',dom:true,cols:['order','model','provider','window','efforts','fast','state'],room:'model',saved:['order','window','efforts','fast','state'],sorts:{order:'asc',model:'asc',provider:'asc',window:'asc',efforts:'asc',fast:'asc',state:'asc'},
  columns:{order:{label:t('순서'),min:48,width:48},model:{label:t('모델'),min:160,width:240},provider:{label:'provider',min:96,width:96},window:{label:t('창'),min:96,width:96},efforts:{label:t('강도'),min:140,width:160},fast:{label:'Fast',min:56,width:56},state:{label:t('상태'),min:120,width:140}}},
 'design-tasks':{name:'design-tasks',key:'design-tasks',label:t('설계 초안 Task'),class:'text-table',dom:true,cols:['id','title','deps','touches'],room:'title',saved:['id','deps','touches'],sorts:{id:'asc',title:'asc',deps:'asc',touches:'asc'},
  columns:{id:{label:'id',min:64,width:64},title:{label:t('제목'),min:160,width:160},deps:{label:'deps',min:96,width:96},touches:{label:'touches',min:96,width:96}}},
 'theme-sample':{name:'theme-sample',key:'theme-sample',label:t('테마 샘플'),class:'text-table',dom:true,cols:['task','status'],room:'task',saved:['status'],sorts:{task:'asc',status:'asc'},
  columns:{task:{label:t('작업'),min:160,width:160},status:{label:t('상태'),min:96,width:96}}}
};
const arrows=new Map(),defs=new Map(),pageValues=new Map(),orders=new Map(),userWidths=new Map(),measureds=new Map();
const fitMax=320;
const pageStorage={getItem:key=>pageValues.get(key)??null,setItem:(key,value)=>pageValues.set(key,String(value))};
// A bare name must still find a configuration-keyed table, or a Markdown head click falls through to the server sorts and rewrites the address.
export const tableDef=table=>typeof table==='string'?tables[table]??defs.get(table)??[...defs.values()].find(def=>def.name===table):table?.name==='compare-pairs'&&table.arms?{...compareTable('compare-pairs',t('비교 쌍 결과'),[['pair',t('쌍')],['task','Task'],...table.arms.map(a=>['arm-'+a.name,a.name])],'task'),memory:'page'}:table;
const definitionOf=table=>table.dataset.tableKey?defs.get(table.dataset.tableKey):tables[table.dataset.table];
const columnOf=(def,key)=>def.columns?.[key]??columns[key];
const firstDir=(def,key)=>def.sorts?.[key]==='desc'?'desc':'asc';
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
   if(column && typeof value==='number' && Number.isFinite(value) && value>=column.min)result[key]=value;
  }
  return result;
 }catch{return {};}
}
const sumWidths=values=>Object.values(values).reduce((n,value)=>n+value,0);
const pairOf=(def,key)=>def.cols.indexOf(def.room)>def.cols.indexOf(key)?def.room:def.cols[def.cols.indexOf(key)+1];
const floorOf=(def,key,heads={})=>Math.max(columnOf(def,key).min,heads[key]||0);
function resizeRange(def,values,key,area=sumWidths(values)) {
 const pair=pairOf(def,key), heads=measureds.get(tableKey(def))?.heads;
 const floor=Math.min(values[pair],floorOf(def,pair,heads)), low=columnOf(def,key).min;
 const end=Math.max(low,values[key]+values[pair]-floor-Math.max(0,sumWidths(values)-area));
 return {low,end,high:Math.max(values[key],end),floor};
}
const savedOf=def=>({...userWidths.get(storageKey(def)),...readWidths(def)});
export function fitWidths(table,area,saved={},content={},heads={}) {
 const def=tableDef(table), room=def.room, ids=def.cols.filter(key=>key!==room);
 const floor=key=>floorOf(def,key,heads);
 const values=Object.fromEntries(ids.map(key=>[key,saved[key]??Math.max(floor(key),Number.isFinite(content[key])&&content[key]>0?Math.min(fitMax,Math.ceil(content[key])):columnOf(def,key).width??floor(key))]));
 const roomMin=Math.max(floor(room),saved[room]||0);
 const spare=ids.filter(key=>saved[key]===undefined).reduce((n,key)=>n+values[key]-floor(key),0);
 const deficit=Math.max(0,sumWidths(values)+roomMin-area), fraction=spare?Math.min(1,deficit/spare):0;
 for(const key of ids)if(saved[key]===undefined)values[key]-=(values[key]-floor(key))*fraction;
 values[room]=Math.max(roomMin,area-sumWidths(values));
 return values;
}
function sortMark(def,order,key) {
 if(order?.sort===key)return order.dir==='desc'?'descending':'ascending';
 if(order?.sort)return 'none';
 return def.defaultSort===key?(firstDir(def,key)==='desc'?'descending':'ascending'):'none';
}
function sizeHandle(key,def) {
 if(def.cols.indexOf(key)===def.cols.length-1)return '';
 const column=columnOf(def,key);
 return `<span class="column-size" data-size="${key}" role="separator" tabindex="0" aria-orientation="vertical" aria-label="${t('{0} 열 너비',column.label)}" aria-valuemin="${column.min}" title="${t('드래그 또는 왼쪽/오른쪽 키 (Shift: 50px), Home/End. Esc: 취소')}"></span>`;
}
function columnHead(key,def,order) {
 const sortable=!!def.sorts?.[key], mark=sortMark(def,order,key), count=order?.filters?.[key]?.size||0;
 const column=columnOf(def,key);
 const text=`<span class="column-label">${headOf(column)}</span>`;
 const label=sortable?`<button class="column-sort" data-sort="${key}" title="${column.label}">${text}${mark==='none'?'':`<span class="chevron ${mark==='ascending'?'up':''}">${order.arrow||''}</span>`}</button>`:text;
 const filter=def.filters?.includes(key)?`<button class="icon-btn column-filter" data-column-filter="${key}" aria-label="${t('{0} 필터',column.label)}${count?t(' · {0}개 선택',count):''}" aria-haspopup="listbox" aria-expanded="false" aria-pressed="${!!count}">${order?.filterIcon||''}</button>`:'';
 return `<th scope="col" data-col="${key}"${sortable?` aria-sort="${mark}"`:''}>${label}${filter}${sizeHandle(key,def)}</th>`;
}
export function tableCols(table) {
 return '<colgroup>'+tableDef(table).cols.map(key=>`<col data-col="${key}">`).join('')+'</colgroup>';
}
export function tableHead(table,order={}) {
 const def=tableDef(table);
 return '<tr>'+def.cols.map(key=>columnHead(key,def,order)).join('')+'</tr>';
}
export function columnMenu(label,searchable) {
 return (searchable?`<input class="menu-search" role="combobox" aria-label="${t('{0} 필터 값 찾기',label)}" aria-autocomplete="list" aria-expanded="true" aria-controls="column-options">`:'')+`<div id="column-options" role="listbox" aria-label="${t('{0} 필터 값',label)}" aria-multiselectable="true"${searchable?'':' tabindex="0"'}></div><div class="menu-actions"><button type="button" class="menu-item" data-column-clear>${t('지우기')}</button></div>`;
}
export function columnFilter(options,selected,esc,check) {
 return options.map(([key,label,count],i)=>`<div id="column-option-${i}" class="menu-item${count?'':' zero'}" role="option" data-column-value="${esc(key)}" aria-selected="${selected.has(key)}" title="${esc(label)}"><span class="menu-check" aria-hidden="true">${selected.has(key)?check:''}</span><span class="menu-label" data-user>${esc(label)}</span><small>${count}</small></div>`).join('');
}
export function tableFrame(table,id,rows='',order={}) {
 const def=tableDef(table), key=tableKey(def);
 defs.set(key,def);
 if(order.arrow)arrows.set(key,order.arrow);
 return `<div class="table-scroll" tabindex="0" role="region" aria-label="${t('{0} 표 가로 스크롤',def.label)}"><table${id?` id="${id}"`:''} class="${def.class}" data-table="${def.name}" data-table-key="${key}">${tableCols(def)}<thead>${tableHead(def,order)}</thead><tbody>${rows}</tbody></table></div>`;
}
export function nextOrder(order={},key,table) {
 const def=tableDef(table), first=firstDir(def,key);
 if(order.sort!==key)return {...order,sort:key,dir:first};
 return order.dir===first?{...order,sort:key,dir:first==='asc'?'desc':'asc'}:{...order,sort:'',dir:''};
}
const orderOf=def=>orders.get(tableKey(def))??{sort:'',dir:''};
export function resetOrders(root=globalThis.document,scope='') {
 for(const key of orders.keys())if(!scope||(defs.get(key)?.orderScope||'project')===scope)orders.delete(key);
 for(const table of root?.querySelectorAll('[data-table]')??[])applyOrder(table);
}
const tagOf=node=>String(node.tagName||node.tag||'').toLowerCase();
const isRow=node=>tagOf(node)==='tr';
const drawnOf=row=>{const raw=row.getAttribute('data-drawn');return raw==null?NaN:Number(raw);};
const spanOf=cell=>Number((cell.getAttribute&&cell.getAttribute('colspan'))||cell.colSpan||1);
function bodySections(table){const bodies=[...table.querySelectorAll('tbody')];return bodies.length?bodies:[table];}
function allRows(table){return bodySections(table).flatMap(body=>[...body.children].filter(isRow));}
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
function compareValues(left,right) {
 const a=String(left??'').trim(), b=String(right??'').trim(), x=Number(a), y=Number(b);
 if(a!=='' && b!=='' && Number.isFinite(x) && Number.isFinite(y))return x-y;
 return a.localeCompare(b,langCode,{numeric:true});
}
function sortRun(run,order) {
 const rows=[...run];
 return rows.sort((a,b)=>{
  const value=order?.sort?compareValues(cellValue(a,order.sort),cellValue(b,order.sort)):0;
  return (order?.dir==='desc'?-value:value)||drawnOf(a)-drawnOf(b);
 });
}
const documentOf=table=>table.ownerDocument??globalThis.document;
const bodyOf=doc=>doc?.body??null;
function focusedIn(table) {
 const doc=documentOf(table), active=doc?.activeElement;
 if(!active || active===bodyOf(doc) || active===table)return null;
 return table.contains?.(active)&&typeof active.focus==='function'?active:null;
}
// Only an explicit span marks a fixed row: a single-column table's ordinary rows also hold one cell.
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
  // Rows already in this order stay untouched, so a cell-only update leaves their nodes, selection and focus alone.
  if(out.length===kids.length && out.every((node,index)=>kids[index]===node))continue;
  for(const node of out)body.append(node);
  moved=true;
 }
 // Moving a row drops the focus of what it held, so the control that survived the update takes it back.
 if(moved && focused && focused.isConnected!==false && documentOf(table)?.activeElement!==focused)focused.focus({preventScroll:true});
}
export function applyOrder(table) {
 if(!table || tagOf(table)!=='table' || table.isConnected===false)return;
 const def=definitionOf(table);
 if(!def?.dom)return;
 markDrawn(table);
 sortRows(table,def,orderOf(def));
 drawHead(table,def,orderOf(def));
}
function applyWidths(table,values,area) {
 const def=definitionOf(table);
 if(!def)return;
 for(const key of def.cols) {
  table.querySelector(`col[data-col="${key}"]`)?.setAttribute('width',values[key]);
  const handle=table.querySelector(`[data-size="${key}"]`);
  if(handle){
   const range=resizeRange(def,values,key,area);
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
function measureContent(table) {
 const cols=[...(table.querySelectorAll?.('col')??[])], heads=[...(table.querySelector?.('thead')?.querySelectorAll('th[data-col]')??[])];
 const kept=[],marks=[],content={},headWidths={};
 const style=(node,key,value)=>{if(!node.style)return;kept.push([node,key,node.style[key]??'']);node.style[key]=value;};
 style(table,'tableLayout','auto');style(table,'width','max-content');style(table,'minWidth','0');
 const widths=cols.map(col=>col.getAttribute('width'));
 for(const col of cols)col.removeAttribute('width');
 for(const head of heads) {
  style(head,'whiteSpace','nowrap');
  for(const label of head.querySelectorAll('.column-label'))style(label,'width','max-content');
  const button=head.querySelector('.column-sort');
  if(button){
   style(button,'maxWidth','none');
   let mark=button.querySelector('.chevron');
   if(!mark){mark=documentOf(table).createElement('span');mark.className='chevron';button.append(mark);marks.push(mark);}
   style(mark,'width','16px');
  }
 }
 for(const head of heads){const width=Number(head.getBoundingClientRect?.()?.width);if(width>0)content[head.dataset.col]=Math.ceil(width);}
 for(const body of table.querySelectorAll?.('tbody, tfoot')??[])style(body,'display','none');
 for(const head of heads){const width=Number(head.getBoundingClientRect?.()?.width);if(width>0)headWidths[head.dataset.col]=Math.ceil(width);}
 for(const mark of marks)mark.remove();
 for(const [node,key,value] of kept.reverse())node.style[key]=value;
 for(const [at,col] of cols.entries())if(widths[at]!=null)col.setAttribute('width',widths[at]);
 return {content,heads:headWidths};
}
const identityOf=table=>table.id||table.getAttribute?.('id')||(table.dataset.table==='markdown'?'':tableKey(definitionOf(table)));
export function bindSizing(root,onEnd) {
 let active=null,suppress=false;
 const seen=new WeakSet(),watched=new Set(),positions=new WeakMap(),pendingScroll=new WeakSet(),view=root.defaultView??globalThis;
 const capture=root.documentElement??documentOf(root)?.documentElement??root;
 const matches=(table)=>active&&tableKey(definitionOf(table))===active.config&&areaOf(table)===active.area;
 function widthsOf(table) {
  const def=definitionOf(table), config=tableKey(def);
  let measured=measureds.get(config);
  if(!measured){measured=measureContent(table);measureds.set(config,measured);}
  return matches(table)?active.values:fitWidths(def,areaOf(table),savedOf(def),measured.content,measured.heads);
 }
 function fit(table) {
  if(!definitionOf(table) || !(areaOf(table)>0))return;
  applyWidths(table,widthsOf(table),areaOf(table));
  if(matches(table))table.setAttribute('data-sizing','true');else table.removeAttribute('data-sizing');
 }
 function layout() {adopt();for(const table of root.querySelectorAll('[data-table]'))fit(table);}
 const Resize=view.ResizeObserver??globalThis.ResizeObserver;
 const resize=Resize?new Resize(()=>layout()):null;
 const content=root.querySelector?.('#content-wrap');
 if(content&&resize)resize.observe(content);
 function adopt() {
  const tables=[...root.querySelectorAll('[data-table]')].filter(table=>definitionOf(table)),boxes=new Set(tables.map(table=>table.closest?.('.table-scroll')).filter(Boolean));
  const scrolls=new Map();
  for(const box of watched)if(!boxes.has(box)){
   const table=box.querySelector?.('[data-table]'),id=table&&identityOf(table);
   if(id)scrolls.set(id,positions.get(box));
   resize?.unobserve(box);watched.delete(box);
  }
  for(const table of tables){
   if(seen.has(table))continue;
   seen.add(table);applyOrder(table);fit(table);
   const box=table.closest?.('.table-scroll'),id=identityOf(table);
   if(box&&id&&typeof scrolls.get(id)==='number'){positions.set(box,scrolls.get(id));pendingScroll.add(box);}
  }
  for(const box of boxes){
   if(!watched.has(box)){watched.add(box);resize?.observe(box);}
   if(!box.checkVisibility())continue;
   if(pendingScroll.delete(box))box.scrollLeft=positions.get(box);
   positions.set(box,box.scrollLeft);
  }
 }
 // A detached element has no CSS box: its scrollLeft getter is already zero.
 root.addEventListener('scroll',event=>{
  const box=event.target;
  if(watched.has(box)&&box.isConnected!==false&&box.checkVisibility())positions.set(box,box.scrollLeft);
 },true);
 const Watch=view.MutationObserver??globalThis.MutationObserver;
 if(Watch&&root.querySelectorAll)new Watch(adopt).observe(root.body??root,{subtree:true,childList:true});
 const handle=event=>event.target.closest?.('.column-size');
 function begin(el,pointer=null,x=0) {
  const table=el.closest('[data-table]'),def=definitionOf(table),key=el.dataset.size,values={...widthsOf(table)},area=areaOf(table);
  active={def,config:tableKey(def),area,values,start:values[key],key,pair:pairOf(def,key),x,pointer,changed:false};
  el.focus({preventScroll:true});layout();
 }
 function change(value) {
  const a=active,range=resizeRange(a.def,a.values,a.key,a.area),next=Math.max(range.low,Math.round(value)),delta=next-a.values[a.key];
  if(!delta)return;
  const overflow=Math.max(0,sumWidths(a.values)-a.area);
  const taken=delta>0?Math.min(delta,a.values[a.pair]-range.floor):-Math.max(0,-delta-overflow);
  a.values={...a.values,[a.key]:next,[a.pair]:a.values[a.pair]-taken};a.changed=true;layout();
 }
 function finish(save) {
  if(!active)return;
  const a=active;active=null;if(a.pointer!==null)suppress=true;
  if(save&&a.changed){
   const stored=readWidths(a.def),extra={...userWidths.get(storageKey(a.def))};
   for(const key of a.def.cols)(a.def.saved.includes(key)?stored:extra)[key]=a.values[key];
   try{(a.def.memory==='page'?pageStorage:globalThis.localStorage).setItem(storageKey(a.def),JSON.stringify(stored));}catch{/* Storage can be disabled; the next calculation reads defaults. */}
   userWidths.set(storageKey(a.def),extra);
  }
  adopt();layout();
  if(a.pointer!==null&&capture.hasPointerCapture?.(a.pointer))capture.releasePointerCapture(a.pointer);
  if(onEnd)onEnd();
 }
 root.addEventListener('pointerdown',event=>{
  const el=handle(event);if(!el || event.button!==0 || active)return;
  event.preventDefault();suppress=false;begin(el,event.pointerId,event.clientX);
  try{capture.setPointerCapture?.(event.pointerId);}catch(error){console.warn('Column pointer capture unavailable:',error.name,error.message);}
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
  if(active?.pointer===event.pointerId&& (type!=='lostpointercapture'||event.target===capture)){suppress=true;finish(false);}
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
  const range=resizeRange(active.def,active.values,active.key,active.area);
   change(key==='Home'?range.low:key==='End'?range.end:active.values[active.key]+(key==='ArrowLeft'?-step:step));
 });
 root.addEventListener('keyup',event=>{
  if(active?.pointer===null && ['ArrowLeft','ArrowRight','Home','End'].includes(event.key))finish(true);
 });
 root.addEventListener('focusout',event=>{if(active?.pointer===null && event.target.dataset?.size===active.key)finish(true);});
 return {layout,get active(){return active!==null;},cancel(){finish(false);}};
}
