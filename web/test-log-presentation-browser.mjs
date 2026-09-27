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
    const call={id:'bundle',sequence:4n,kind:'investigation',worker:'worker/haru',status:'pending',subjects:['web/run-progress.js'],members:[
      {id:'call-1',key:'run-a/dispatch-a/call-1',summary:'파일 읽기',subject:'web/run-progress.js',status:'completed'},
      {id:'call-1',key:'run-b/dispatch-b/call-1',summary:'관련 코드 찾기',subject:'작업공간',status:'pending',query:'PRIVATE_QUERY',argv:'PRIVATE_ARGV'}
    ]};
    const tool=presentation.createPublicTool(call,{speaker:'worker/haru',record:'activity'});root.append(tool);tool.open=true;
    const progress=tool.querySelector('.log-tool-status').textContent;
    const original=tool,focus=tool.querySelector('summary'),firstCall=tool.querySelector('.log-call-detail');focus.focus();call.status='partial_failure';call.members[1].status='failed';presentation.updatePublicTool(tool,call);
    return {plain,final,broken:{strong:!!broken.querySelector('strong'),text:broken.textContent},progress,tool:tool.textContent,details:tool.querySelectorAll('.log-call-detail').length,stable:tool===original&&tool.open&&document.activeElement===focus&&firstCall===tool.querySelector('.log-call-detail'),all:root.textContent};
  })()`);
  assert.deepEqual(result.plain, { text: '**streaming** <script>unsafe</script>', strong: false, script: false });
  assert.equal(result.final.strong, 'streaming');
  assert.equal(result.final.script, false);
  assert.equal(result.broken.strong, false, 'interrupted prefix is never finalized as Markdown');
  assert.match(result.broken.text, /미완성.*수신 중단/);
  assert.equal(result.progress, '1 완료 · 1 실행 중');
  assert.equal(result.details, 2, 'same call ID in different Runs keeps two scoped detail rows');
  assert.match(result.tool, /코드 조사 2건.*일부 실패.*파일 읽기.*web\/run-progress\.js.*완료.*관련 코드 찾기.*작업공간.*실패/s);
  assert.equal(result.stable, true, 'bundle update preserves details node, expansion and focused summary');
  assert.doesNotMatch(result.all, /PRIVATE_MALFORMED_STRUCTURED_OUTPUT|PRIVATE_ARGUMENT|PRIVATE_OUTPUT|PRIVATE_ERROR|PRIVATE_QUERY|PRIVATE_ARGV/);
  await command('Emulation.setDeviceMetricsOverride', { width: 560, height: 820, deviceScaleFactor: 1, mobile: false });
  const shot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
  await writeFile(path.join(scratch, 'readable-log.png'), Buffer.from(shot.data, 'base64'));
  console.log('PASS: plain stream, one safe Markdown finalize, interrupted prefix and private Tool suppression');
}
