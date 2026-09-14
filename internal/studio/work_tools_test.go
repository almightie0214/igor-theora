package studio

import (
	"reflect"
	"testing"
)

func TestWorkToolsRespectAnalysisAndProcessExecutionScope(t *testing.T) {
	ceiling := []string{"workspace.read", "workspace.write", "process.run", "unimplemented.tool"}
	if got := WorkToolNames(ceiling, "analysis", true); len(got) != 0 {
		t.Fatal("sealed analysis gained filesystem/process Tools", got)
	}
	if got := WorkToolNames(ceiling, "agent", false); !reflect.DeepEqual(got, []string{"workspace.read", "workspace.write"}) {
		t.Fatal("unsupported execution capability exposed", got)
	}
	if got := WorkToolNames(ceiling, "agent", true); !reflect.DeepEqual(got, ceiling[:3]) {
		t.Fatal("implemented capability lost", got)
	}
}
