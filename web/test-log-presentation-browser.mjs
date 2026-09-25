import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testLogPresentationBrowser(evaluate, command, scratch) {
  const result = await evaluate(`(async () => {
    const presentation = await import('/log-presentation.js');
    const root = document.createElement('section'); root.className='run-detail'; document.querySelector('#app').replaceChildren(root);
    presentation.renderLogBody(root, {OutputContract:'implementation_result',Response:true,Result:{content:[
      {text:'PRIVATE_MALFORMED_STRUCTURED_OUTPUT'},
      {call:{id:'private-call',name:'process.run',arguments:{secret:'PRIVATE_ARGUMENT'}}}
    ]},ToolResults:[{Call:'private-call',Status:'failed',Output:'PRIVATE_OUTPUT',Error:'PRIVATE_ERROR'}]});
    const partial={id:'live-item',sequence:1n,text:'**streaming** <script>unsafe</script>',complete:false,interrupted:false};
    const item=presentation.createPublicItem(partial,{speaker:'development.implement',record:'dispatch'});root.append(item);
    const plain={text:item.querySelector('[data-public-body]').textContent,strong:!!item.querySelector('strong'),script:!!item.querySelector('script')};
    partial.sequence=2n;partial.complete=true;presentation.updatePublicItem(item,partial);
    const final={text:item.querySelector('[data-public-body]').textContent,strong:item.querySelector('strong')?.textContent,script:!!item.querySelector('script')};
    const interrupted={id:'broken',sequence:3n,text:'**unfinished**',complete:false,interrupted:true};
    const broken=presentation.createPublicItem(interrupted,{speaker:'development.implement',record:'dispatch'});root.append(broken);
    const call={id:'call',sequence:4n,name:'process.run',status:'succeeded'};
    const tool=presentation.createPublicTool(call,{speaker:'development.implement',record:'dispatch'});root.append(tool);
    return {plain,final,broken:{strong:!!broken.querySelector('strong'),text:broken.textContent},tool:tool.textContent,all:root.textContent};
  })()`);
  assert.deepEqual(result.plain, { text: '**streaming** <script>unsafe</script>', strong: false, script: false });
  assert.equal(result.final.strong, 'streaming');
  assert.equal(result.final.script, false);
  assert.equal(result.broken.strong, false, 'interrupted prefix is never finalized as Markdown');
  assert.match(result.broken.text, /미완성.*수신 중단/);
  assert.match(result.tool, /명령 실행.*완료.*공개된 Tool 상태만 표시/);
  assert.doesNotMatch(result.all, /PRIVATE_MALFORMED_STRUCTURED_OUTPUT|PRIVATE_ARGUMENT|PRIVATE_OUTPUT|PRIVATE_ERROR/);
  await command('Emulation.setDeviceMetricsOverride', { width: 560, height: 820, deviceScaleFactor: 1, mobile: false });
  const shot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(scratch, 'readable-log.png'), Buffer.from(shot.data, 'base64'));
  console.log('PASS: plain stream, one safe Markdown finalize, interrupted prefix and private Tool suppression');
}
