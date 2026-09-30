import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testMarkdownBrowser(evaluate, command, scratch) {
  const result = await evaluate(`(async () => {
    const {logText}=await import('/log-text.js');
    const {mountRunDetail}=await import('/run-detail.js');
    const {renderLogBody}=await import('/log-presentation.js');
    sessionStorage.clear();document.querySelector('#app').replaceChildren();
    const source=['# 제목','첫째 줄','둘째 줄','','','## 세부 사항','3. 셋째','4. 넷째','   - **중첩 항목**','','> 인용문','','| 항목 | 값 |','| --- | ---: |','| 상태 | **정상** |','','- [x] 완료 항목','','\\u0060\\u0060\\u0060go','func main() {','  println("hello")','}','\\u0060\\u0060\\u0060','','[안전한 링크](https://example.com)','[차단 링크](javascript&#58;alert(1))','','<script>alert(1)</script>','<img src=x onerror=alert(1)>'].join('\\n');
    const task={ID:'t',Description:source,Workflow:{WorkflowRun:'markdown-workflow',Units:[]}},goal={Bundle:{Project:'md',ID:'g',Graph:{ID:'graph',Revision:1},Tasks:[task]}};
    const api=async()=>({Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:goal.Bundle}},Runs:[]}},Studio:{Status:'ok',Data:{Runs:[]}}});
    window.markdownDispose=mountRunDetail(document.querySelector('#app'),goal,task,api);
    const detail=document.querySelector('[data-specification]');
    const log=document.createElement('div');log.className='run-detail';document.querySelector('#app').append(log);
    renderLogBody(log,{Response:true,Result:{content:[{role:'assistant',text:source}]}});
    const read=container=>({heading:container.querySelector('h1')?.textContent,breaks:container.querySelector('p')?.querySelectorAll('br').length,blankLines:container.querySelectorAll('.log-prose > br').length,start:container.querySelector('ol')?.start,nested:container.querySelector('ol ul strong')?.textContent,table:container.querySelector('tbody td strong')?.textContent,code:container.querySelector('pre code')?.textContent,quote:container.querySelector('blockquote')?.textContent,task:container.querySelector('input[type=checkbox]')?.checked,safe:!container.querySelector('script,img,iframe,a[href^="javascript:"]')});
    return {detail:read(detail),log:read(log),preview:log.querySelector('.log-preview').textContent,collapsedMessages:log.querySelectorAll('details').length,taskText:detail.querySelector('.markdown-task').textContent};
  })()`);
  assert.deepEqual(result.detail,result.log);
  assert.equal(result.detail.heading,'제목');assert.equal(result.detail.breaks,1);assert.ok(result.detail.blankLines>=1);
  assert.equal(result.detail.start,3);assert.equal(result.detail.nested,'중첩 항목');assert.equal(result.detail.table,'정상');
  assert.match(result.detail.code,/func main\(\) \{\n  println/);assert.match(result.detail.quote,/인용문/);
  assert.equal(result.detail.task,true);assert.equal(result.detail.safe,true);assert.doesNotMatch(result.preview,/\*\*중첩 항목\*\*/);
  assert.equal(result.preview,'에이전트 메시지'); assert.equal(result.collapsedMessages,0,'message bodies remain directly visible');
  assert.equal(result.taskText,'완료 항목');
  await command('Emulation.setDeviceMetricsOverride',{width:560,height:900,deviceScaleFactor:1,mobile:false});
  const shot=await command('Page.captureScreenshot',{captureBeyondViewport:true});
  await writeFile(path.join(scratch,'markdown.png'),Buffer.from(shot.data,'base64'));
  await evaluate('markdownDispose()');
  console.log('PASS: shared detail/log GFM headings, nested/ordered/task lists, tables, line/blank breaks, code whitespace and inert HTML/URLs');
}
