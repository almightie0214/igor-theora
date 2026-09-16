import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testLogPresentationBrowser(evaluate, command, scratch) {
  const result = await evaluate(`(async () => {
    const { renderLogBody } = await import('/log-presentation.js');
    const { renderResults } = await import('/run-evidence.js');
    const root = document.createElement('section'); root.className='run-detail'; document.querySelector('#app').replaceChildren(root);
    renderLogBody(root, {OutputContract:'token_assessment', Response:true, Result:{content:[{role:'assistant',text:JSON.stringify({Request:'private-looking-request',State:'advancing',Evidence:['internal binding hash'],Plan:'Internal plan',Remaining:[{Calls:18}]})}]},Records:[{Kind:'retry_disposition',Recovery:{Action:'abandon_and_retry',Reason:'supervisor_assessment_incomplete',NextAction:'admit_new_invocation',EstimatedTokens:1200,ChargeBasis:'encoded_input_estimate_plus_output_reserve'}}]});
    const budget = root.textContent;
    renderLogBody(root, {OutputContract:'implementation_result',Response:true,Result:{content:[
      {id:'narration',role:'assistant',text:'**기존 계약**을 확인하고 있습니다.\\n\\n- \\u0060AGENTS.md\\u0060 확인\\n- 다음으로 테스트 실행\\n\\n<script>unsafe</script> [나쁜 링크](javascript:alert(1))'},
      {call:{id:'read',name:'workspace.read',arguments:{path:'AGENTS.md'}}},
      {call:{id:'process',name:'process.run',arguments:{executable:'git',args:['status','--short']}}},
      {call:{id:'pending',name:'workspace.write',arguments:{path:'docs/design.md',content:'private argument payload'}}},
      {call:{id:'bad',name:'workspace.read',arguments:{path:'x',extra:true}}}
    ]},ToolResults:[{Call:'read',Status:'succeeded',Output:'repository rules',Size:16},{Call:'process',Status:'failed',Error:'process launch failed',Output:'executable not found',Truncated:true},{Call:'bad',Status:'failed',Error:'invalid_argument',Code:'invalid_argument',NextAction:'correct_arguments',Effect:'none',Output:'{"code":"invalid_argument"}'}]});
    const tools=[...root.querySelectorAll('.log-tool')].map(el=>({text:el.textContent,open:el.open}));
    const safe=!root.querySelector('script,a[href^="javascript:"]');
    renderLogBody(root, {OutputContract:'implementation_result',Response:true,Result:{content:[{text:JSON.stringify({contract:'implementation_result',summary:'설계 문서를 작성했습니다.',reference:'internal-artifact-id'})}]}});
    renderLogBody(root, {Response:true,StreamFailure:{Phase:'read'},Events:[{kind:'delta',item:'partial',delta:'연결이 끊겨도 남아 있는 응답'}]});
    renderLogBody(root, {OutputContract:'implementation_result',Response:true,Result:{content:[{call:{name:'workspace.patch',arguments:{files:{}}}},{text:JSON.stringify({contract:'implementation_result',summary:'잘못된 형식 뒤에도 보이는 보고',findings:{}})}]}});
    renderLogBody(root, {OutputContract:'implementation_result',Response:true,Result:{content:[{text:JSON.stringify({contract:'implementation_result',summary:'부분 작업 보존',stop:{reason:'권한 필요',completed:['소스 확인'],remaining:['수정 적용'],evidence:['Crew denial'],resume_condition:'권한 승인',next_action:'승인 요청'}})}]},Records:[{Kind:'submission_processing',Submission:{code:'invalid_role_submission',next_action:'correct_role_submission',issues:[{path:'$.extra',reason:'unknown field',expected:'admitted field'}]}}]});
    renderLogBody(root, {Response:true,Records:[{Kind:'confirmation',Effect:'ended',Usage:{input:{value:17,unit:'tokens',inclusion:'total',source:'provider_receipt'},output:{value:11,unit:'tokens',inclusion:'total',source:'provider_receipt'},cache_read:{value:0,unit:'tokens',inclusion:'included_in_input',source:'provider_receipt'},cache_write:{value:2,unit:'tokens',inclusion:'additional',source:'provider_receipt'},reasoning:{value:5,unit:'tokens',inclusion:'included_in_output',source:'provider_receipt'}}}]});
    renderLogBody(root, {Response:true,Records:[{Kind:'recovery_decision',Recovery:{Action:'wait_for_evidence',Reason:'provider_effect_uncertain',NextAction:'confirm_provider_effect'}}]});
    const evidence = document.createElement('section');
    renderResults(evidence, {Stop:{Reason:'권한 필요',Completed:['소스 확인'],Remaining:['수정 적용'],Evidence:['Crew denial receipt'],ResumeCondition:'권한 승인',NextAction:'승인 요청'}}, null);
    return {budget,tools,safe,text:root.textContent,evidence:evidence.textContent,strong:root.querySelector('strong')?.textContent,code:root.querySelector('.log-prose code')?.textContent};
  })()`);
  assert.match(result.budget, /예산 감독작업 예산 산정 응답 수신/);
  assert.match(result.budget, /로컬 소비 포기.*추정 차감 1,200 token.*실제 사용량 아님/s);
  assert.match(result.tools[0].text, /workspace.readAGENTS.md완료/);
  assert.match(result.tools[1].text, /process.rungit status --short실패/);
  assert.equal(result.tools[1].open, false);
  assert.match(result.tools[1].text, /executable not found.*일부 출력/s);
  assert.match(result.tools[2].text, /결과 대기/);
  assert.match(result.tools[3].text, /invalid_argument/);
  assert.match(result.tools[3].text, /필드 근거/);
  assert.match(result.tools[3].text, /실행 효과 없음/);
  assert.equal(result.safe, true);
  assert.equal(result.strong, '기존 계약');
  assert.equal(result.code, 'AGENTS.md');
  assert.doesNotMatch(result.text, /private argument payload|internal-artifact-id|"Request"|"arguments"/);
  assert.match(result.text, /설계 문서를 작성했습니다/);
  assert.match(result.text, /연결이 끊겨도 남아 있는 응답/);
  assert.match(result.text, /잘못된 형식 뒤에도 보이는 보고/);
  assert.match(result.text, /업무 중단: 권한 필요/);
  assert.match(result.text, /Role 제출 거절.*invalid_role_submission/s);
  assert.match(result.text, /\$\.extra.*unknown field/s);
  assert.match(result.text, /기대값 admitted field/);
  assert.match(result.text, /거절 근거에 맞춰 같은 역할 계약으로 새 제출/);
  assert.match(result.text, /provider 실제 사용량.*입력 17 tokens.*출력 11 tokens.*캐시 읽기 0 tokens.*캐시 쓰기 2 tokens.*추론 5 tokens/s);
  assert.match(result.text, /모델 호출 복구 대기.*provider_effect_uncertain.*다음 행동 confirm_provider_effect/s);
  assert.match(result.evidence, /근거: Crew denial receipt/);
  await command('Emulation.setDeviceMetricsOverride', {width:560,height:820,deviceScaleFactor:1,mobile:false});
  const shot=await command('Page.captureScreenshot',{captureBeyondViewport:true});
  await writeFile(path.join(scratch,'readable-log.png'),Buffer.from(shot.data,'base64'));
  console.log('PASS: budget JSON suppressed by owner purpose, prose Markdown/XSS, tool targets/receipts/errors, pending status and submission summary');
}
