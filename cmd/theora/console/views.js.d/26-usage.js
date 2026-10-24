export function usageSummary(totals) {
 const cols=[['uncached',t('uncached 입력')],['input',t('전체 입력 (캐시 포함)')],['cache',t('캐시 적중')],['output',t('출력')],['responses' in totals?'responses':'runs','responses' in totals?t('응답 수'):t('run 수')]];
 return cols.map(([key,label])=>key==='cache'?t('캐시 적중 {0}',cacheHit(totals)[1]):`${key==='runs'?'run':key==='responses'?t('응답'):label} ${totals[key].toLocaleString()}`).join(' · ');
}
const cacheHit = totals => {
 const input=Number(totals.input)||0, uncached=Number(totals.uncached)||0;
 return input>0?[(input-uncached)/input,((input-uncached)/input*100).toFixed(1)+'%']:['','—'];
};
export function usage(data,goals=[],by='goal') {
 const model='responses' in data.total;
 const jev=by==='goal' && 'jev' in data.total;
 const cols=[[by,by==='goal'?'Goal':by==='stage'?t('역할'):t('모델')],['uncached',t('uncached 입력')],['input',t('전체 입력 (캐시 포함)')],['cache',t('캐시 적중')],['output',t('출력')],[model?'responses':'runs',model?t('응답 수'):t('run 수')],...(model?[]:[['failed',t('실패')]]),...(jev?[['jev',t('Jev (추정)')]]:[])];
 const def={name:'usage',label:t('사용량'),class:'usage-table',dom:true,memory:'page',cols:cols.map(([key])=>key),room:by,saved:cols.slice(1).map(([key])=>key),sorts:Object.fromEntries(cols.map(([key])=>[key,'asc'])),
  columns:Object.fromEntries(cols.map(([key,label])=>[key,{label,min:key===by?160:64,width:key===by?160:64}]))};
 const max=Math.max(1,...data.rows.map(r=>r.uncached));
 const project=projectSource()?.find(p=>p.current)?.id;
 const label=r=>{
  if(by!=='goal')return by==='stage'?stageName(r.id):r.id;
  const goal=goals.find(g=>g.id===r.id)||{id:r.id,title:r.id};
  return goalLabel({...goal,project:goal.project||project},true);
 };
 const rows=data.rows.map(r=>`<tr><td data-col="${by}">${clipped(label(r),'',by!=='stage')}</td>${cols.slice(1).map(([key])=>{
  if(key==='cache'){const [value,text]=cacheHit(r);return numericCell(key,value,text);}
  const value=r[key], text=['uncached','input','output'].includes(key)?value.toLocaleString():esc(value);
  return numericCell(key,key==='jev'?String(value).replace(/^\$/,''):value,text+(key==='uncached'?`<progress value="${value}" max="${max}"></progress>`:''));
 }).join('')}</tr>`).join('');
 return data.rows.length?tableFrame(def,'',rows,{arrow:icons.down}):empty(t('사용량이 없습니다.'));
}
// No balance API exists, so this is an estimate table, not a balance.
export function judgeUsage(j) {
 if(!j)return '';
 const rows=[['today',t('오늘 (UTC)')],['month',t('이번 달 (UTC)')],['all',t('전체')]].map(([k,label])=>`<tr><td data-col="period">${label}</td>${['requests','input','output'].map(key=>numericCell(key,j[k][key],j[k][key].toLocaleString())).join('')}${numericCell('cost',String(j[k].cost).replace(/^\$/,''),esc(j[k].cost))}</tr>`).join('');
 return `<section class="judge-usage" id="judge-usage"><h3>${esc(j.name)}</h3>${tableFrame('jev-usage','',rows,{arrow:icons.down})}<small>${j.cap?t('월 상한 {0} · {1}% · ',esc(j.cap),j.percent):''}${esc(t(j.status))} · ${t('잔액은 {0}에서 확인',`<a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">${t('TypeSafe 콘솔')}</a>`) }</small></section>`;
}
export function judgeLine(j) {
 if(!j)return '';
 const cap=j.cap?` / ${esc(j.cap)} · ${j.percent}%`:'';
 return `<div class="card" id="judge-line"><div class="row"><strong>Jev</strong><span class="badge ${j.status==='정상'?'':'warning'}">${esc(t(j.status))}</span></div><small>${t('이번 달 {0} (추정)',esc(j.month.cost))}${cap}</small><a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">${t('TypeSafe 콘솔')}</a></div>`;
}
