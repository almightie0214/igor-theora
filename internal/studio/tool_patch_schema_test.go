package studio

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"testing"
)

func TestNativeToolDefinitionsSurvivePersistence(t *testing.T) {
	definitions := nativeToolDefinitions([]string{"workspace.read", "workspace.write", "workspace.patch", "source.read", "process.run"})
	raw, err := json.Marshal(definitions)
	if err != nil {
		t.Fatal(err)
	}
	var persisted []InvocationToolDefinition
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	// Context and dispatch fences compare the protected request after loading it.
	if !reflect.DeepEqual(definitions, persisted) {
		t.Fatal("native Tool definitions change during protected request persistence")
	}
}

func TestPatchSchemaOperationFields(t *testing.T) {
	type objectSchema struct {
		Type                 string
		Properties           map[string]json.RawMessage
		Required             []string
		AdditionalProperties bool
	}
	var schema struct {
		Properties struct {
			Files struct {
				MinItems int
				Items    struct{ AnyOf []objectSchema }
			}
		}
	}
	definitions := nativeToolDefinitions([]string{"workspace.patch"})
	if err := json.Unmarshal(definitions[0].Schema, &schema); err != nil {
		t.Fatal(err)
	}
	files := schema.Properties.Files
	if files.MinItems != 1 || len(files.Items.AnyOf) != 3 {
		t.Fatal("patch schema must require a nonempty batch of operation-specific objects")
	}
	want := map[string][]string{
		"create": {"content", "operation", "path"},
		"update": {"hunks", "operation", "path"},
		"delete": {"operation", "path"},
	}
	for _, branch := range files.Items.AnyOf {
		var op struct{ Enum []string }
		if err := json.Unmarshal(branch.Properties["operation"], &op); err != nil || len(op.Enum) != 1 {
			t.Fatalf("branch must select exactly one operation: %+v", op)
		}
		keys := []string{}
		for key := range branch.Properties {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		sort.Strings(branch.Required)
		expected, ok := want[op.Enum[0]]
		if !ok || branch.Type != "object" || branch.AdditionalProperties || !reflect.DeepEqual(keys, expected) || !reflect.DeepEqual(branch.Required, expected) {
			t.Fatalf("schema fields differ from wire contract for %s: %+v", op.Enum[0], branch)
		}
		delete(want, op.Enum[0])
	}
}

func TestPatchWireContractExamples(t *testing.T) {
	var cases []struct {
		Name      string
		Arguments json.RawMessage
		Valid     bool
	}
	raw, err := os.ReadFile("testdata/patch-contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			_, err := decodeNativeTool(InvocationToolCall{ID: "call", Invocation: "inv", Name: "workspace.patch", Arguments: c.Arguments})
			if (err == nil) != c.Valid {
				t.Fatalf("valid=%t, decode error=%v", c.Valid, err)
			}
		})
	}
}
