package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestPublishRejectsInvalidUTF8(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	root, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"\xff", "\xfe"} {
		c := PublishCommand{Project: "project", CommandID: "same", Bundle: validBundle()}
		c.Bundle.Objective = bad
		assertUTF8Rejected(t, root, c)
	}
	// Walk every populated string, including named ID/key/enum types and policy.
	c := PublishCommand{Project: "project", CommandID: "same", Bundle: validBundle()}
	rejectEachString(t, root, reflect.ValueOf(&c).Elem(), &c)
	for _, table := range []string{"flow_goals", "flow_tasks", "flow_graphs", "flow_work_progress", "flow_events", "flow_receipts"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial %s: %d %v", table, count, err)
		}
	}
	// Even an existing receipt must not hide malformed input through replacement.
	c.Bundle.Objective = "\ufffd"
	if _, err := root.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Bundle.Objective = "\xff"
	assertUTF8Rejected(t, root, c)
	got, err := root.QueryBundle(ctx, "project", "goal-id", 0)
	if err != nil || got.ID != "goal-id" || got.Key != "goal" || got.Objective != "\ufffd" {
		t.Fatalf("stored identity/content: %+v %v", got, err)
	}
}

func assertUTF8Rejected(t *testing.T, root Root, c PublishCommand) {
	t.Helper()
	_, err := root.Publish(context.Background(), c)
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Code != InvalidDefinition {
		t.Fatalf("expected typed UTF-8 rejection: %v", err)
	}
}

func rejectEachString(t *testing.T, root Root, v reflect.Value, c *PublishCommand) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		old := v.String()
		v.SetString("\xff")
		assertUTF8Rejected(t, root, *c)
		v.SetString(old)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			rejectEachString(t, root, v.Field(i), c)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			rejectEachString(t, root, v.Index(i), c)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			rejectEachString(t, root, v.Elem(), c)
		}
	}
}
