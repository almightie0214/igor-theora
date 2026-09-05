package bridge

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestNewComposesDistinctTypedRoots(t *testing.T) {
	root := New()
	if reflect.TypeOf(root.flow) != reflect.TypeOf(flow.Root{}) {
		t.Fatalf("flow root type = %T", root.flow)
	}
	if reflect.TypeOf(root.crew) != reflect.TypeOf(crew.Root{}) {
		t.Fatalf("crew root type = %T", root.crew)
	}
	if reflect.TypeOf(root.studio) != reflect.TypeOf(studio.Root{}) {
		t.Fatalf("studio root type = %T", root.studio)
	}
}
