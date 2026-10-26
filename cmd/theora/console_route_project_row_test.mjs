import assert from 'node:assert/strict';
import {boot,flush,$,document,mediaDefaults,setExecutionControls} from './console_dom_fixture.mjs';

setExecutionControls({A:{contract:1,available:true,generation:1,auto_start:false}});
for(const touch of [false,true]) {
 mediaDefaults.set('(hover: none), (pointer: coarse)',touch);
 boot('http://fixture.invalid/projects');await flush();
 for(const [source,name] of [['A','Alpha'],['B','Beta']]) {
  const row=document.querySelector(`.project-table [data-project="${source}"]`).closest('tr');
  const triggers=row.querySelectorAll('[aria-haspopup="menu"]');
  assert.equal(triggers.length,1,'each project row must have only its project menu');
  const trigger=triggers[0];assert.equal(trigger.dataset.action,'project-menu');
  const execution=row.querySelectorAll('[data-action="bulk-execution"]');
  assert.equal(execution.length,source==='A'?1:0);
  if(source==='A') {
   assert.equal(execution[0].closest('[popover]'),null,'the execution toggle must stay outside menus');
   assert.equal(execution[0].checkVisibility(),true,'the execution toggle must remain usable in the row');
  }
  assert.equal(trigger.checkVisibility(),true);
  trigger.click();await flush();
  const menu=row.querySelector('[role="menu"]');
  assert.equal(menu.matches(':popover-open'),true);
  const rename=menu.querySelector('[data-action="project-rename"]');
  assert.equal(rename.textContent,'이름 수정');assert.equal(rename.checkVisibility(),true);
  rename.click();await flush();
  assert.equal($('project-dialog').open,true);
  assert.equal($('project-dialog').getAttribute('aria-label'),'이름 수정');
  assert.equal($('project-name').value,name);
  $('project-dialog').querySelector('[data-action="project-cancel"]').click();await flush();
 }
 console.log(`PASS project row ${touch?'touch':'desktop'}: one project menu, inline contract-1 execution toggle and rename dialog`);
}
mediaDefaults.delete('(hover: none), (pointer: coarse)');setExecutionControls({});
