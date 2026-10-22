export function usageSummary(totals) {
 const cols=[['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['cache','캐시 적중'],['output','출력'],['responses' in totals?'responses':'runs','responses' in totals?'응답 수':'run 수']];
 return cols.map(([key,label])=>key==='cache'?`캐시 적중 ${cacheHit(totals)[1]}`:`${key==='runs'?'run':key==='responses'?'응답':label} ${totals[key].toLocaleString()}`).join(' · ');
}
// Cache hits come from the two input columns the server already sends: the share of the whole
// input that was not uncached. No input means no rate.
const cacheHit = totals => {
 const input=Number(totals.input)||0, uncached=Number(totals.uncached)||0;
 return input>0?[(input-uncached)/input,((input-uncached)/input*100).toFixed(1)+'%']:['','—'];
};
export function usage(data,goals=[],by='goal') {
 const model='responses' in data.total;
 const jev=by==='goal' && 'jev' in data.total;
 const cols=[[by,by==='goal'?'Goal':by==='stage'?'역할':'모델'],['uncached','uncached 입력'],['input','전체 입력 (캐시 포함)'],['cache','캐시 적중'],['output','출력'],[model?'responses':'runs',model?'응답 수':'run 수'],...(model?[]:[['failed','실패']]),...(jev?[['jev','Jev (추정)']]:[])];
 const def={name:'usage',label:'사용량',class:'usage-table',dom:true,memory:'page',cols:cols.map(([key])=>key),room:by,saved:cols.slice(1).map(([key])=>key),sorts:Object.fromEntries(cols.map(([key])=>[key,'asc'])),
  columns:Object.fromEntries(cols.map(([key,label])=>[key,{label,min:key===by?160:64,width:key===by?160:64}]))};
 const max=Math.max(1,...data.rows.map(r=>r.uncached));
 const label=r=>by==='goal'?goalLabel(goals.find(g=>g.id===r.id)||{id:r.id,title:r.id},true):by==='stage'?stageName(r.id):r.id;
 const rows=data.rows.map(r=>`<tr><td data-col="${by}">${clipped(label(r),'',by!=='stage')}</td>${cols.slice(1).map(([key])=>{
  if(key==='cache'){const [value,text]=cacheHit(r);return numericCell(key,value,text);}
  const value=r[key], text=['uncached','input','output'].includes(key)?value.toLocaleString():esc(value);
  return numericCell(key,key==='jev'?String(value).replace(/^\$/,''):value,text+(key==='uncached'?`<progress value="${value}" max="${max}"></progress>`:''));
 }).join('')}</tr>`).join('');
 return data.rows.length?tableFrame(def,'',rows,{arrow:icons.down}):empty('사용량이 없습니다.');
}
// judgeUsage is the Jev (TypeSafe) table, apart from provider rows. No balance API exists.
export function judgeUsage(j) {
 if(!j)return '';
 const rows=[['today','오늘 (UTC)'],['month','이번 달 (UTC)'],['all','전체']].map(([k,label])=>`<tr><td data-col="period">${label}</td>${['requests','input','output'].map(key=>numericCell(key,j[k][key],j[k][key].toLocaleString())).join('')}${numericCell('cost',String(j[k].cost).replace(/^\$/,''),esc(j[k].cost))}</tr>`).join('');
 return `<section class="judge-usage" id="judge-usage"><h3>${esc(j.name)}</h3>${tableFrame('jev-usage','',rows,{arrow:icons.down})}<small>${j.cap?`월 상한 ${esc(j.cap)} · ${j.percent}% · `:''}${esc(j.status)} · 잔액은 <a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔</a>에서 확인</small></section>`;
}
// judgeLine is the sidebar Jev line: this month's estimate, cap, status and console link.
export function judgeLine(j) {
 if(!j)return '';
 const cap=j.cap?` / ${esc(j.cap)} · ${j.percent}%`:'';
 return `<div class="card" id="judge-line"><div class="row"><strong>Jev</strong><span class="badge ${j.status==='정상'?'':'warning'}">${esc(j.status)}</span></div><small>이번 달 ${esc(j.month.cost)} (추정)${cap}</small><a href="${esc(j.url)}" target="_blank" rel="noopener noreferrer">TypeSafe 콘솔</a></div>`;
}
