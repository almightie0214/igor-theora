package crew

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func unicodeCommand() PublishCommand {
	return PublishCommand{
		Project: "프로젝트", Command: "설정", SchemaVersion: ConfigSchemaVersion,
		Registry: Registry{
			Roles:    []Role{{ID: "검토자", Output: OutputReview, Tendency: TendencyDeep, RequiredCapabilities: []Capability{"분석"}}},
			Agents:   []Agent{{ID: "직원", Role: "검토자"}},
			Profiles: []AgentProfile{{ID: "프로필", Agent: "직원", Role: "검토자", Output: OutputReview, Tendency: TendencyDeep, RequiredCapabilities: []Capability{"추론"}}},
		},
	}
}

func TestPublishRejectsInvalidUTF8WithoutReceipt(t *testing.T) {
	cases := map[string]func(*PublishCommand, string){
		"project": func(c *PublishCommand, s string) { c.Project = ProjectKey(s) },
		"command": func(c *PublishCommand, s string) { c.Command = CommandID(s) },
		"role": func(c *PublishCommand, s string) {
			c.Registry.Roles[0].ID = RoleID(s)
			c.Registry.Agents[0].Role = RoleID(s)
			c.Registry.Profiles[0].Role = RoleID(s)
		},
		"agent": func(c *PublishCommand, s string) {
			c.Registry.Agents[0].ID = AgentID(s)
			c.Registry.Profiles[0].Agent = AgentID(s)
		},
		"profile":                 func(c *PublishCommand, s string) { c.Registry.Profiles[0].ID = ProfileID(s) },
		"agent role reference":    func(c *PublishCommand, s string) { c.Registry.Agents[0].Role = RoleID(s) },
		"profile role reference":  func(c *PublishCommand, s string) { c.Registry.Profiles[0].Role = RoleID(s) },
		"profile agent reference": func(c *PublishCommand, s string) { c.Registry.Profiles[0].Agent = AgentID(s) },
		"role capability":         func(c *PublishCommand, s string) { c.Registry.Roles[0].RequiredCapabilities[0] = Capability(s) },
		"profile capability":      func(c *PublishCommand, s string) { c.Registry.Profiles[0].RequiredCapabilities[0] = Capability(s) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			db, store := openTestStore(t, filepath.Join(t.TempDir(), "utf8.sqlite"))
			for _, invalid := range []string{"\xff", "\xfe"} {
				c := unicodeCommand()
				mutate(&c, invalid)
				if _, err := store.Publish(ctx, c); err == nil {
					t.Errorf("accepted invalid UTF-8 %q", invalid)
				}
			}
			for _, table := range []string{"crew_revisions", "crew_receipts"} {
				var count int
				if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
					t.Fatalf("%s count %d: %v", table, count, err)
				}
			}
		})
	}
}

func TestPublishUnicodeRoundTrip(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "unicode.sqlite")
	db, store := openTestStore(t, path)
	c := unicodeCommand()
	first, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if first.Project != c.Project || !reflect.DeepEqual(first.Registry, c.Registry) {
		t.Fatalf("changed Unicode: %+v", first)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, store = openTestStore(t, path)
	got, err := store.Query(ctx, c.Project, first.Revision)
	if err != nil || !reflect.DeepEqual(got, first) {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	replay, err := store.Publish(ctx, c)
	if err != nil || !reflect.DeepEqual(replay, first) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
}
