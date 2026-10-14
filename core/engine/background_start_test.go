package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestBackgroundStart(t *testing.T) {
	t.Parallel()
	for _, want := range []error{nil, errors.New("work failed")} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			t.Parallel()
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			e := &Engine{wake: make(chan struct{}, 1)}
			j := &backgroundJob{runID: 19, chatID: 23, turnID: 29}
			woke := make(chan struct{}, 2)
			e.deps.AfterWake = func() { woke <- struct{}{} }
			var child context.Context
			e.startBackground(parent, &e.retro, j, func(ctx context.Context) error {
				child = ctx
				if e.retro != j || j.runID != 19 || j.chatID != 23 || j.turnID != 29 || j.cancel == nil || cap(j.done) != 1 {
					return errors.New("slot and metadata must be published before immediate work")
				}
				if ctx == parent || ctx.Err() != nil {
					return errors.New("work must get a live child context")
				}
				return want
			})
			awaitSignal(t, woke)
			// Wake follows delivery. The deferred cancel follows Wake, not collection.
			if len(j.done) != 1 || len(e.wake) != 1 || e.retro != j {
				t.Fatal("completion/wake missing or worker cleared slot")
			}
			awaitSignal(t, child.Done())
			if child.Err() != context.Canceled || parent.Err() != nil {
				t.Fatal("child context cleanup affected parent", child.Err(), parent.Err())
			}
			if err := collectBackground(&e.retro); err != want || e.retro != nil {
				t.Fatal("completion changed", err, want)
			}
			if err := collectBackground(&e.retro); err != nil || len(j.done) != 0 || len(woke) != 0 {
				t.Fatal("completion or wake delivered more than once", err)
			}
			select {
			case _, open := <-j.done:
				t.Fatal("completion channel must remain empty and open", open)
			default:
			}
		})
	}
}

func TestBackgroundStartCancel(t *testing.T) {
	t.Parallel()
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := &Engine{wake: make(chan struct{}, 1)}
	started, woke := make(chan struct{}, 2), make(chan struct{}, 2)
	e.deps.AfterWake = func() { woke <- struct{}{} }
	var children [2]context.Context
	slots := []**backgroundJob{&e.brief, &e.retro}
	jobs := []*backgroundJob{{runID: 31}, {runID: 37, chatID: 41, turnID: 43}}
	for i, slot := range slots {
		e.startBackground(parent, slot, jobs[i], func(ctx context.Context) error {
			children[i] = ctx
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		})
	}
	awaitSignal(t, started)
	awaitSignal(t, started)
	if err := collectBackground(&e.retro); err != nil || e.retro != jobs[1] {
		t.Fatal("running slot changed", err)
	}
	jobs[0].cancel()
	awaitSignal(t, woke)
	if children[1].Err() != nil || parent.Err() != nil || len(jobs[1].done) != 0 {
		t.Fatal("individual cancellation affected another job or parent")
	}
	if err := collectBackground(&e.brief); err != context.Canceled || e.brief != nil {
		t.Fatal("cancel error changed", err)
	}
	if err := collectBackground(&e.brief); err != nil {
		t.Fatal("cancel error delivered twice", err)
	}
	// Parent cancellation still reaches the other worker, with the same error.
	cancel()
	awaitSignal(t, woke)
	if err := collectBackground(&e.retro); err != context.Canceled || e.retro != nil {
		t.Fatal("parent cancel error changed", err)
	}
	if len(woke) != 0 {
		t.Fatal("extra wake")
	}
}

func TestBackgroundStartWiring(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		file, function, slot, metadata, work string
	}{
		{"brief.go", "startBrief", "brief", "&backgroundJob{runID: a.runID}", "e.runBrief(workCtx, a, *b)"},
		{"designer.go", "startDesignTurn", "slot", "&backgroundJob{runID: a.runID, chatID: turn.ChatID, turnID: turn.ID}", "e.runDesigner(workCtx, a, turn)"},
		{"retro.go", "startRetro", "retro", "&backgroundJob{runID: a.runID}", "e.runRetro(workCtx, a, spec, runs, s.Limits.SharedPaths)"},
		{"maestro.go", "startMaestro", "maestro", "&backgroundJob{runID: a.runID}", "e.runMaestroMode(workCtx, a, packet, false)"},
		{"curator.go", "checkCurator", "curator", "&backgroundJob{runID: a.runID}", "e.runCurator(workCtx, a, batch, s)"},
		{"goal_review.go", "startGoalReview", "goalReview", "&backgroundJob{runID: id}", "e.runGoalReview(workCtx, task, goal, id)"},
		{"retro_cards.go", "startCardSync", "cardSync", "&backgroundJob{}", "e.syncCards(workCtx, ids)"},
	} {
		t.Run(tc.function, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, tc.file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			var fn *ast.FuncDecl
			for _, decl := range file.Decls {
				if candidate, ok := decl.(*ast.FuncDecl); ok && candidate.Name.Name == tc.function {
					fn = candidate
				}
			}
			if fn == nil {
				t.Fatal("missing start function")
			}
			call := backgroundStartCall(t, fset, fn)
			if len(call.Args) != 4 {
				t.Fatal("startBackground must take context, slot, metadata and work")
			}
			slot := backgroundSlotSyntax(t, fset, fn, tc.slot)
			for i, want := range []string{"ctx", slot, tc.metadata} {
				if got := backgroundSyntax(t, fset, call.Args[i]); got != want {
					t.Fatalf("argument %d = %s, want %s", i, got, want)
				}
			}
			work, ok := call.Args[3].(*ast.FuncLit)
			if !ok || len(work.Body.List) != 1 {
				t.Fatal("work must directly return the role execution result")
			}
			ret, ok := work.Body.List[0].(*ast.ReturnStmt)
			if !ok || len(ret.Results) != 1 || backgroundSyntax(t, fset, ret.Results[0]) != tc.work {
				t.Fatal("work context, role execution or snapshot arguments changed")
			}
		})
	}
}

func backgroundSlotSyntax(t *testing.T, fset *token.FileSet, fn *ast.FuncDecl, slot string) string {
	if slot != "slot" {
		return "&e." + slot
	}
	if !strings.Contains(backgroundSyntax(t, fset, fn.Body), "e.designers[turn.ChatID] = slot") {
		t.Fatal("designer slot not published to chat map")
	}
	return "&slot"
}

func backgroundStartCall(t *testing.T, fset *token.FileSet, fn *ast.FuncDecl) *ast.CallExpr {
	var start *ast.CallExpr
	count := 0
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.GoStmt, *ast.ChanType:
			t.Error("start function owns a goroutine or completion channel")
		case *ast.SendStmt:
			if sel, ok := n.Chan.(*ast.SelectorExpr); ok && sel.Sel.Name == "done" {
				t.Error("start function sends its own completion")
			}
		case *ast.CallExpr:
			name := backgroundSyntax(t, fset, n.Fun)
			switch name {
			case "e.startBackground":
				start, count = n, count+1
			case "context.WithCancel", "e.Wake":
				t.Error("start function duplicates shared lifecycle", name)
			}
		}
		return true
	})
	if count != 1 {
		t.Fatalf("startBackground calls = %d, want exactly one", count)
	}
	return start
}

func backgroundSyntax(t *testing.T, fset *token.FileSet, node ast.Node) string {
	var out bytes.Buffer
	if err := format.Node(&out, fset, node); err != nil {
		t.Fatal(err)
	}
	return out.String()
}
