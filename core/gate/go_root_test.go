package gate

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func checkCommandGoRoot(t *testing.T) {
	for _, test := range []struct {
		name, root string
		err        error
		want       []string
	}{
		{"replace", "selected", nil, []string{"GOROOT=selected", "TMP=run", "GH_CONFIG_DIR=private"}},
		{"unselected", "", nil, []string{"goroot=parent", "TMP=run", "GH_CONFIG_DIR=private"}},
		{"cancel", "", context.Canceled, []string{"goroot=parent", "TMP=run", "GH_CONFIG_DIR=private"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := []string{"goroot=parent", "TMP=run", "GH_CONFIG_DIR=private"}
			ctx := context.WithValue(context.Background(), struct{}{}, "same context")
			argv := []string{"selected-go", "test", "./..."}
			got, err := commandGoRoot(ctx, "selected-cwd", argv, env, func(received context.Context, dir string, args, values []string) (string, error) {
				if received != ctx || dir != "selected-cwd" || !reflect.DeepEqual(args, argv) || !reflect.DeepEqual(values, env) {
					t.Error("resolver received a different execution")
					return "", errors.New("wrong execution")
				}
				return test.root, test.err
			})
			if !errors.Is(err, test.err) || !reflect.DeepEqual(got, test.want) {
				t.Fatal("root/environment or cancellation changed", got, err)
			}
		})
	}
}
