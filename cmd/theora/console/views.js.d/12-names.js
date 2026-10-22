export const statusNames={pending:'대기',ready:'대기',running:'실행 중',blocked:'막힘',done:'완료',paused:'일시정지',closed:'닫힘',stopped:'정지',succeeded:'완료',failed:'실패',cancelled:'취소됨',completed:'완료',interrupted:'중단됨',open:'열림',draining:'정지 중',starting:'시작 중',idle:'대기'};
export const roleNames={designer:'설계자',implementer:'구현자',reviewer:'검토자',maestro:'조율자',briefer:'보고자',curator:'정리자',retro:'회고자'};
export const stageNames={implement:'구현',review:'검토',gate:'Gate',merge:'병합',goal_review:'Goal 리뷰',design:'설계',design_review:'설계 검토',prepare:'준비',capture:'후보 기록',release:'배포',brief:'보고',curate:'정리',retro:'회고',maestro:'조율'};
export const executionNames={unselected:'미선택',waiting:'실행 대기',paused:'일시정지',active:'실행 중',stopping:'일시정지 중'};
export const statusName=value=>statusNames[value]||value;
export const roleName=value=>roleNames[value]||value;
export const taskStatuses=['running','paused','blocked','pending','done','closed'];
export const stageName=value=>stageNames[value]||value;
export const executionName=value=>executionNames[value]||value;
export const progress=(total,done)=>`전체 ${total} / 완료 ${done}`;
export const processText=(attempt,round)=>`시도 ${attempt??'—'} · 검토 ${round??0}회차`;
// Translate only the generated prefix; gate commands/paths after it stay verbatim.
export function runHeading(header) {
 return String(header||'').replace(/^(run \d+ )(.+)\/a(\d+)\/(\w+)(?:-r(\d+))? \[(\w+)\]/,(_,prefix,path,attempt,stage,round,status)=>prefix+path+' · '+stageName(stage)+' · '+processText(attempt,round)+' ['+statusName(status)+']').replace(/^(병합 tree gate · run \d+ )\[(\w+)\]/,(_,prefix,status)=>prefix+'['+statusName(status)+']');
}
const stageRoles={implement:'구현자',review:'검토자',design:'설계자',design_review:'검토자',brief:'보고자',curate:'정리자',retro:'회고자',maestro:'조율자',goal_review:'검토자',gate:'Gate',merge:'조율자',watch:'감시'};
export const runRole=stage=>stageRoles[stage]||stageName(stage);
export function runMeta(header) {
 const text=String(header||''), main=text.match(/^run \d+ .+\/a\d+\/(\w+)(?:-r(\d+))? \[\w+\](.*)$/);
 if(main)return {role:runRole(main[1]),round:main[2]?`${main[2]}회차`:'',extra:main[3]||''};
 const gate=text.match(/^병합 tree gate · run \d+ \[\w+\](.*)$/);
 if(gate)return {role:'Gate',round:'',extra:gate[1]||''};
 return {role:runHeading(text),round:'',extra:''};
}
