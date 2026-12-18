package taskloop_test

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A candidate can damage its private cache. The next check must still run,
// starting from the original base content and no other worker state.
func TestSRTTaskVerifiedBuild(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	f := newTask(t)
	f.opts.StartWorker = nil
	const check = `const fs=require('fs'),path=require('path'),crypto=require('crypto')
const key=crypto.createHash('sha256').update('base').digest('hex')
const root=process.env.GOCACHE,dir=path.join(root,key.slice(0,2)),archive=path.join(dir,key+'-d')
const junk=path.join(root,'private.txt')
if(!fs.existsSync('publication.txt')){
  fs.mkdirSync(dir,{recursive:true})
  fs.writeFileSync(archive,'base')
  fs.writeFileSync(junk,'not a cache entry')
}else{
  if(fs.existsSync(junk) || fs.readFileSync(archive,'utf8')!=='base' || !fs.existsSync(path.join(root,'testexpire.txt')))throw Error('not the verified cache')
  fs.writeFileSync(archive,'candidate')
  if(fs.readFileSync('publication.txt','utf8')!=='ready')throw Error('not ready')
}`
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: "node verify.cjs"}}}, map[string]string{"verify.cjs": check})
	f.coord = turns(gatePropose(false, call("propose_done", "reason", "draft")), gateRepair("p1", 1))
	f.impl = turns(respond(write("publication.txt", "draft"), done()), respond(write("publication.txt", "ready"), gateFixed("finish publication", "", 1)))
	f.review = turns(gateClosed(true, 1), testdir.NoFindings())
	f.finish()
	if got := f.file("publication.txt"); got != "ready" {
		t.Fatal(got)
	}
}
