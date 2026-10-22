import {card,graphLayout,graphRoutes} from './graph.js';
import {tableFrame,tableDef,columnCount} from './table.js';
export {columnCount,tableFrame};

export const themes=[
 {id:'light',name:'기본 라이트',scheme:'light'},
 {id:'dark',name:'기본 다크',scheme:'dark'},
 {id:'paper-clay',name:'점토',scheme:'light'},
 {id:'parchment',name:'양피지',scheme:'light'},
 {id:'newsprint',name:'신문',scheme:'light'},
 {id:'mint',name:'민트',scheme:'light'},
 {id:'apricot',name:'살구',scheme:'light'},
 {id:'plum-ink',name:'자주',scheme:'light'},
 {id:'raspberry',name:'산딸기',scheme:'light'},
 {id:'grass',name:'잔디',scheme:'light'},
 {id:'lavender',name:'라벤더',scheme:'light'},
 {id:'peach',name:'복숭아',scheme:'light'},
 {id:'moss',name:'이끼',scheme:'light'},
 {id:'lime-void',name:'라임',scheme:'dark'},
 {id:'emerald',name:'에메랄드',scheme:'dark'},
 {id:'coral-void',name:'산호',scheme:'dark'},
 {id:'plum',name:'자두',scheme:'dark'},
 {id:'walnut',name:'호두',scheme:'dark'},
 {id:'deep-sea',name:'심해',scheme:'dark'},
 {id:'night-sky',name:'밤하늘',scheme:'dark'},
 {id:'deep-green',name:'심록',scheme:'dark'},
 {id:'stage',name:'무대',scheme:'dark'},
 {id:'graphite',name:'흑연',scheme:'dark'},
 {id:'paper-plane',name:'종이비행기',scheme:'dark'},
 {id:'rust',name:'녹',scheme:'dark'},
 {id:'wine',name:'포도주',scheme:'dark'},
 {id:'teal-deep',name:'청록',scheme:'dark'},
 {id:'indigo-star',name:'노랑별',scheme:'dark'},
];

export const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
export function themeCards(themes, customs, current) {
 return [...themes,...customs].map(({id,name,scheme,base})=>`<button type="button" class="theme-card" data-theme="${esc(base||id)}" data-scheme="${esc(scheme)}" ${base?`data-custom="${esc(id)}"`:""} aria-pressed="${id===current}">
  <span class="theme-mock" aria-hidden="true">
   <span class="theme-run">구현자 <span>run 12</span></span>
   <span class="theme-log"><span class="theme-read">읽기</span> console.js</span>
   <span class="theme-log theme-note">변경 사항을 확인합니다</span>
   <span class="theme-actions"><span class="theme-primary">시작</span><span class="theme-link">상세 보기</span></span>
  </span><span>${esc(name)}</span></button>`).join('')+`<button type="button" class="theme-card" data-maker>${icons.plus}<span>직접 만들기</span></button>`;
}
