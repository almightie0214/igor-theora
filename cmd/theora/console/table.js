// Screen-specific rows and groups stay in views.js; only the frame is shared.
export const columns = {
 goal:{label:'Goal',width:320}, id:{label:'ID',width:64}, title:{label:'제목',width:320},
 status:{label:'상태',width:210}, attempt:{label:'Attempt',width:80}, touches:{label:'Touches',width:140},
 updated:{label:'갱신',width:100}, commit:{label:'Commit',width:140}, completed:{label:'완료',width:115}
};
export const screens = {
 board:['goal','id','title','status','attempt','touches','updated'],
 goals:['id','title','status'], done:['goal','id','title','attempt','commit','completed']
};
export const columnCount = screen => screens[screen].length;
export function tableFrame(screen, id, rows='') {
 // Fixed IDs keep their default width; the title receives spare viewport space.
 const ids=screens[screen], width=ids.reduce((total,key)=>total+columns[key].width,0);
 return `<div class="table-scroll" tabindex="0" role="region" aria-label="${screen==='done'?'완료':'Task'} 표 가로 스크롤"><table width="${width}"${id?` id="${id}"`:''} class="task-table ${screen==='goals'?'goal-board':screen==='done'?'done-table':''}" data-table="${screen}"><colgroup>${ids.map(key=>`<col data-col="${key}"${key==='title'?'':` width="${columns[key].width}"`}>`).join('')}</colgroup><thead><tr>${ids.map(key=>`<th scope="col" data-col="${key}">${columns[key].label}</th>`).join('')}</tr></thead><tbody>${rows}</tbody></table></div>`;
}
