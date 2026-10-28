package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func compareAt(minutes int) time.Time {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
}

func compareDB(t *testing.T, dir string) *sql.DB {
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func compareEqual(t *testing.T, got, want any) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v; want %+v", got, want)
	}
}

func compareSQL(t *testing.T, db *sql.DB, query string, args ...any) {
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func consoleCompareFixture(t *testing.T, id string, sources ...string) (string, *store.Store, *sql.DB) {
	dir, s, cfg := compareFixture(t)
	data := comparePlanJSON(id, "a", "b")
	if len(sources) > 0 {
		var plan comparePlan
		if err := json.Unmarshal(data, &plan); err != nil {
			t.Fatal(err)
		}
		plan.Tasks = sources
		var err error
		data, err = json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
	}
	if code, err := compareRegister(context.Background(), s, data, cfg, io.Discard); code != 0 || err != nil {
		t.Fatalf("register: %d %v", code, err)
	}
	db := compareDB(t, dir)
	compareSQL(t, db, "UPDATE goals SET created_at=? WHERE id=?", compareAt(0).Format(time.RFC3339), "theora-compare-"+id)
	compareSQL(t, db, "UPDATE tasks SET status='pending',attempt=0 WHERE goal_id=?", "theora-compare-"+id)
	return dir, s, db
}

func caseConsoleComparePlan(t *testing.T) {
	testHome(t)
	dir, s, _ := compareFixture(t)
	ctx := context.Background()
	candidates, err := consoleCompareCandidates(ctx, s, url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	compareEqual(t, candidates["without_tools"], engine.CompareTools())
	path := settingsFileIn("theora.json")
	writeTestFile(t, path, `{"roles":{"reviewer":[{"provider":"codex","model":"reviewer","effort":"high"}]},"models":{"shown":["codex:first","claude:second","codex:other","codex:reviewer","claude:grader"],"capabilities":{"codex:first":{"context_tokens":400000},"claude:second":{"context_tokens":200000},"codex:other":{"context_tokens":300000},"codex:reviewer":{"context_tokens":250000,"reasoning_efforts":["high"]},"claude:grader":{"context_tokens":200000,"reasoning_efforts":["high"]}}}}`)
	c := &consoleControl{home: dir}
	target := consoleTarget{Path: dir, Store: s}
	valid := string(comparePlanJSON("console-settings", "a", "b"))
	for _, role := range []string{"reviewer", "grader"} {
		t.Run(role, func(t *testing.T) {
			data := valid
			if role == "reviewer" {
				data = strings.Replace(data, `"b":{"implementer":`, `"b":{"reviewer":[{"provider":"codex","model":"reviewer","effort":"low"}],"implementer":`, 1)
			} else {
				data = strings.Replace(data, `"model":"grader","effort":"high"`, `"model":"grader","effort":"low"`, 1)
			}
			if _, code, err := c.compareAdd(ctx, []byte(data), target); code != 400 || err == nil {
				t.Fatal("unsupported effort accepted", code, err)
			}
			if _, err := s.Goal(ctx, "theora-compare-console-settings"); !errors.Is(err, store.ErrGoalNotFound) {
				t.Fatal("invalid comparison was registered", err)
			}
		})
	}
	// An omitted reviewer is an execution-setting snapshot, not a new catalog pick.
	settings := readFileString(t, path)
	settings = strings.Replace(settings, `"model":"reviewer"`, `"model":"gpt-6.1-sol"`, 1)
	writeTestFile(t, path, strings.Replace(settings, `"codex:other","codex:reviewer","claude:grader"`, `"codex:other","claude:grader"`, 1))
	if _, code, err := c.compareAdd(ctx, []byte(valid), target); code != 200 || err != nil {
		t.Fatal(code, err)
	}
	tasks, err := s.Tasks(ctx, "theora-compare-console-settings")
	if err != nil || len(tasks) != 4 || tasks[0].Status != graph.ReadyStatus {
		t.Fatal(tasks, err)
	}
}

func caseConsoleCompareReport(t *testing.T) {
	testHome(t)
	dir := consoleModuleDir(t, "console_dom_fixture.mjs")
	writeTestFile(t, filepath.Join(dir, "compare_report_test.mjs"), `
import assert from 'node:assert/strict';
import {boot,document,V} from './console_dom_fixture.mjs';
boot('http://fixture.invalid/compare');
const role={provider:'codex',model:'impl',effort:'high',fallback:[{provider:'claude',model:'next'}]};
const data={id:'sample',goal:'g',goal_seq:1,created_at:'2026-01-01T00:00:00Z',stopped:true,grader:{provider:'claude',model:'judge'},arms:[{name:'a',implementer:role,reviewer:{provider:'codex',model:'review'},without:['delegate'],contracts:'123456789'}],tasks:{total:1,done:1,running:0},pairs_total:1,summary:[{arm:'a',n:1,passed:1,grade_passed:1,grade_blocking:2,r1_passed:1,rounds_mean:1,questions:3,outcomes:{},findings:2,cause_unresolved:1,cause_total:2,cache_rate:null,lines_median:null}],paired:[{arm:'b',n:1,better:1,equal:0,worse:0,rounds_delta:-1,wall_delta:2,tokens_delta:30,token_ratio:2}],pairs:[{pair:1,source:'g/t',arms:{a:{task:'p1-a',finished:true,outcome:'passed',grade:'pass',grade_blocking:2,attempt:1,rounds:1,tokens:123,wall_min:4}}}]};
const target=document.createElement('div');document.body.append(target);target.innerHTML=V.compareReport(data);
assert.match(target.textContent,/claude\/judge/);
assert.match(document.body.textContent,/codex\/review/);
assert.match(document.body.textContent,/claude\/next/);
assert.match(document.body.textContent,/delegate/);
assert.match(document.body.textContent,/12345678/);
assert.match(document.body.textContent,/pass \(2\)/);
assert.match(document.body.textContent,/123/);
assert.match(document.body.textContent,/–/);
for(const name of ['compare-arms','compare-summary','compare-cost','compare-paired','compare-pairs']) assert.ok(target.querySelector('[data-table="'+name+'"]'));
for(const rate of [null,0,0.5]) {
 const view=document.createElement('div');view.innerHTML=V.compareReport({...data,summary:[{...data.summary[0],cache_rate:rate,implement_uncached:12345}]});
 const cost=view.querySelector('[data-table="compare-cost"]');
 const cell=cost.querySelector('tbody [data-col="cache_rate"]');
 assert.equal(cost.querySelector('th[data-col="cache_rate"] .column-label').textContent,'캐시 히트');
 assert.equal(cell.textContent,'—');assert.equal(cell.getAttribute('data-sort-value'),'');
 assert.equal(cell.querySelector('[data-tip]').dataset.tip,'수치별 제공 여부 미확인');
 assert.equal(cell.querySelector('[data-tip]').getAttribute('tabindex'),'0');
 const tokens=cost.querySelector('tbody [data-col="implement_uncached"]');
 assert.equal(tokens.textContent,'12345');assert.equal(tokens.getAttribute('data-sort-value'),'12345');
}
const paired=target.querySelector('[data-table="compare-paired"] tbody tr');
assert.ok(paired,'paired result row is present');
const fields=['arm','n','better','equal','worse','rounds_delta','wall_delta','tokens_delta','token_ratio'];
assert.deepEqual(fields.map(key=>paired.querySelector('[data-col="'+key+'"]').textContent),['b','1','1','0','0','-1','2','30','2']);
`)
	runConsoleBrowser(t, dir, "compare_report_test.mjs")
}

func caseConsoleCompareDialog(t *testing.T) {
	testHome(t)
	dir := consoleModuleDir(t, "console_dom_fixture.mjs")
	writeTestFile(t, filepath.Join(dir, "compare_plan_test.mjs"), `
import assert from 'node:assert/strict';
import {boot,flush,run,document,apiOverrides,$,V,Element} from './console_dom_fixture.mjs';
const matches=Element.prototype.matches;
Element.prototype.matches=function(selector){return (!selector.includes(':checked')||this.checked)&&matches.call(this,selector);};
const models={codex:[{id:'impl',reasoning_efforts:['high'],service_tiers:[{id:'priority',name:'Fast'}]}],claude:[{id:'review',reasoning_efforts:['high']},{id:'grade',reasoning_efforts:['high']}]};
apiOverrides.set('/api/settings',{models});
apiOverrides.set('/api/compare',{compares:[]});
apiOverrides.set('/api/compare/candidates',{rows:[],total:0,without_tools:['delegate','run']});
boot('http://fixture.invalid/compare');await flush();
V.setProviderSource(()=>[{id:'codex',name:'Codex',connected:true},{id:'claude',name:'Claude',connected:true}]);
await run('compareDialog()');await flush();
const form=$('compare-form'),cards=[...document.querySelectorAll('.compare-arm-card')];
const pick=(entry,key)=>entry.querySelector('[data-pick="'+key+'"]').click();
for(const card of cards)pick(card.querySelector('[data-compare-role=implementer]'),'codex:impl');
form.dispatchEvent({type:'submit',bubbles:true,preventDefault(){}});await flush();
assert.equal($('compare-error').textContent,'심판 모델을 선택하세요.');
pick(form.querySelector('[data-compare-role=grader]'),'claude:grade');
pick(cards[0].querySelector('[data-compare-role=reviewer]'),'claude:review');
cards[0].querySelector('[name=without][value=delegate]').checked=true;
cards[0].querySelector('[name=contracts]').value='experiments/contracts';
cards[0].querySelector('.fast-toggle').click();
run("state.compareForm.selected.add('source/one')");
const plan=JSON.parse(run('JSON.stringify(comparePlan(state.compareForm))'));
assert.deepEqual(plan.grader,[{provider:'claude',model:'grade',effort:'high',service_tier:'default'}]);
assert.deepEqual(plan.arms.a,{implementer:[{provider:'codex',model:'impl',effort:'high',service_tier:'priority'}],reviewer:[{provider:'claude',model:'review',effort:'high',service_tier:'default'}],without:['delegate'],contracts:'experiments/contracts'});
assert.deepEqual(plan.arms.b,{implementer:[{provider:'codex',model:'impl',effort:'high',service_tier:''}]});
assert.deepEqual(plan.tasks,['source/one']);
cards[0].querySelector('[data-action=compare-model-clear]').click();
assert.equal(Object.hasOwn(JSON.parse(run('JSON.stringify(comparePlan(state.compareForm))')).arms.a,'reviewer'),false);
console.log('PASS comparison dialog: required grader, optional reviewer, server tool choices, contract path and Fast reach plan');
`)
	runConsoleBrowser(t, dir, "compare_plan_test.mjs")
}
