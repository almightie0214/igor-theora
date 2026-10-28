export const statusNames={pending:t('대기'),ready:t('대기'),running:t('실행 중'),blocked:t('막힘'),done:t('완료'),paused:t('일시정지'),closed:t('닫힘'),stopped:t('정지'),succeeded:t('완료'),failed:t('실패'),cancelled:t('취소됨'),completed:t('완료'),interrupted:t('중단됨'),open:t('열림'),draining:t('정지 중'),starting:t('시작 중'),idle:t('대기')};
export const roleNames={designer:t('설계자'),implementer:t('구현자'),reviewer:t('검토자'),advisor:t('검토자'),maestro:t('조율자'),briefer:t('보고자'),curator:t('정리자'),retro:t('회고자'),checker:t('착륙 확인'),librarian:t('사서')};
export const stageNames={implement:t('구현'),review:t('검토'),advisor:t('검토'),gate:'Gate',merge:t('병합'),goal_review:t('Goal 최종 검토'),design:t('설계'),design_review:t('설계 검토'),prepare:t('준비'),capture:t('후보 기록'),release:t('배포'),brief:t('보고'),curate:t('정리'),retro:t('회고'),check:t('착륙 확인'),grade:t('심판'),maestro:t('조율')};
export const executionNames={unselected:t('미선택'),waiting:t('실행 대기'),paused:t('일시정지'),active:t('실행 중'),stopping:t('일시정지 중')};
export const statusName=value=>statusNames[value]||value;
export const roleName=value=>roleNames[value]||value;
export const taskStatuses=['running','paused','blocked','pending','done','closed'];
export const stageName=value=>stageNames[value]||value;
export const executionName=value=>executionNames[value]||value;
export const progress=(total,done)=>t('전체 {0} / 완료 {1}',total,done);
export const processText=(attempt,round)=>t('시도 {0} · 검토 {1}회차',attempt??'—',round??0);
export function runHeading(header) {
 return String(header||'').replace(/^(run \d+ )(.+)\/a(\d+)\/(\w+)(?:-r(\d+))? \[(\w+)\]/,(_,prefix,path,attempt,stage,round,status)=>prefix+path+' · '+stageName(stage)+' · '+processText(attempt,round)+' ['+statusName(status)+']').replace(/^(병합 tree gate · run \d+ )\[(\w+)\]/,(_,prefix,status)=>prefix.replace('병합 tree gate',t('병합 tree gate'))+'['+statusName(status)+']').replace(' · 병합 tree gate 중',t(' · 병합 tree gate 중'));
}
const stageRoles={implement:t('구현자'),review:t('검토자'),advisor:t('검토자'),design:t('설계자'),design_review:t('검토자'),brief:t('보고자'),curate:t('정리자'),retro:t('회고자'),check:t('착륙 확인'),grade:t('심판'),maestro:t('조율자'),goal_review:t('검토자'),gate:'Gate',merge:t('조율자'),watch:t('감시')};
export const runRole=stage=>stageRoles[stage]||stageName(stage);
export function runMeta(header) {
 const text=String(header||''), main=text.match(/^run \d+ .+\/a\d+\/(\w+)(?:-r(\d+))? \[\w+\](.*)$/);
 if(main)return {role:runRole(main[1]),round:main[2]?t('{0}회차',main[2]):'',extra:(main[3]||'').replace(' · 병합 tree gate 중',t(' · 병합 tree gate 중'))};
 const gate=text.match(/^병합 tree gate · run \d+ \[\w+\](.*)$/);
 if(gate)return {role:'Gate',round:'',extra:gate[1]||''};
 return {role:runHeading(text),round:'',extra:''};
}
