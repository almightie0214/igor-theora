package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type UsageTotals struct {
	Unknown int64 `json:"unknown"`
	// Subscriptions are the calls that a subscription pays, and CLI those that a CLI makes. Agents are those of an agent that
	// a person wrote down, of which it is not known what pays. A key pays the rest.
	Subscriptions     int64    `json:"subscriptions"`
	Agents            int64    `json:"agents"`
	CLI               int64    `json:"cli"`
	HostCLI           int64    `json:"host_cli"`
	Calls             int64    `json:"calls"`
	Input             int64    `json:"input"`
	NewInput          int64    `json:"new_input"`
	CachedInput       int64    `json:"cached_input"`
	CacheWrite        int64    `json:"cache_write"`
	Output            int64    `json:"output"`
	CachePercent      *float64 `json:"cache_percent"`
	CacheUnknown      int64    `json:"cache_unknown"`
	CacheWriteUnknown int64    `json:"cache_write_unknown"`
}

func (u *UsageTotals) Scan(value any) error {
	var data sql.NullString
	if err := data.Scan(value); err != nil {
		return err
	}
	return json.Unmarshal([]byte(data.String), u)
}

// providerIDs lists the built-in providers of a kind for a query.
func providerIDs(is func(codex.Provider) bool) string {
	var ids []string
	for _, p := range codex.Providers {
		if is(p) {
			ids = append(ids, "'"+p.ID+"'")
		}
	}
	return strings.Join(ids, ",")
}

// input counts cache hits and cache writes; new_input is what is left of it.
var usageTotals = `json_object(
 'calls', count(*),
 'unknown', count(*) FILTER (WHERE input IS NULL OR output IS NULL),
 'subscriptions',count(*) FILTER (WHERE provider IN (` + providerIDs(codex.Provider.BySubscription) + `)),
 'agents',count(*) FILTER (WHERE provider LIKE 'acp:%'),
 'host_cli',count(*) FILTER (WHERE coalesce(host_cli,provider='claude-cli')),
 'cli',count(*) FILTER (WHERE provider IN (` + providerIDs(func(p codex.Provider) bool { return p.Transport() == "cli" }) + `) OR provider LIKE 'acp:%'),
 'input', coalesce(sum(input),0),
 'new_input', coalesce(sum(input - coalesce(cached_input,0) - coalesce(cache_write,0)),0),
 'cached_input', coalesce(sum(cached_input),0),
 'cache_write', coalesce(sum(cache_write),0),
 'output', coalesce(sum(output),0),
 'cache_percent', 100.0 * sum(cached_input) / nullif(sum(input) FILTER (WHERE cached_input IS NOT NULL),0),
 'cache_unknown', count(*) - count(cached_input),
 'cache_write_unknown', count(*) - count(cache_write))`

// Item lists and the schedule history need totals, including those of a packed item.
func itemTotals(id, direct string) string {
	const fields = "provider,input,cached_input,cache_write,output,host_cli"
	return `(SELECT ` + usageTotals + ` FROM (SELECT ` + fields + ` FROM usage WHERE ` + direct + `
 UNION ALL SELECT ` + fields + ` FROM (` + archivedUsage + ` WHERE a.item=` + id + `)))`
}

var taskTotals = itemTotals("t.id", "task_id=t.id")

var roundTotals = `(SELECT ` + usageTotals + ` FROM usage WHERE task_id=r.task_id AND round=r.number)`
var pieceTotals = `(SELECT ` + usageTotals + ` FROM usage WHERE task_id=p.task_id AND piece_id=p.id)`
var sessionTotals = `(SELECT ` + usageTotals + ` FROM usage WHERE session_id=s.id)`

type RoleUsage struct {
	Role  string      `json:"role"`
	Usage UsageTotals `json:"usage"`
}

func roleUsage(db queryer, id string) ([]RoleUsage, error) {
	return readRows(db, "SELECT role,"+usageTotals+" FROM usage WHERE task_id=? GROUP BY role ORDER BY role", func(r *sql.Rows, u *RoleUsage) error {
		return r.Scan(&u.Role, &u.Usage)
	}, id)
}

// UsageRow is one group of the usage report. Provider is set when grouping by model or account,
// Kind, Title and Repo when grouping by the Task or conversation that made the calls.
type UsageRow struct {
	Key      string      `json:"key"`
	Provider string      `json:"provider,omitempty"`
	Kind     string      `json:"kind,omitempty"`
	Title    string      `json:"title,omitempty"`
	Repo     string      `json:"repo,omitempty"`
	Archived bool        `json:"archived,omitzero"`
	Usage    UsageTotals `json:"usage"`
}

type UsageReport struct {
	Rows  []UsageRow   `json:"rows"`
	Total UsageTotals  `json:"total"`
	Calls []ModelCalls `json:"-"`
}

// usageGroups holds, per grouping, the key and the columns shown beside it.
var usageGroups = map[string]string{
	"provider": "u.provider,'','','',''",
	"model":    "u.model,u.provider,'','',''",
	"account":  "u.account,u.provider,'','',''",
	"role":     "u.role,'','','',''",
	"owner":    "i.id,'',iif(i.id LIKE 'C-%','conversation','task'),coalesce(t.spec->>'title',c.title,i.title,''),coalesce(t.repo,c.repo,i.repo,'')",
	"date":     "date(u.recorded_at,'localtime'),'','','',''",
}

// ValidGroup rejects unknown groupings before any archives are read.
func (scope UsageScope) ValidGroup() bool { return usageGroups[scope.By] != "" }

// UsageScope is the calls of a project from a time until another, zero for no end, grouped as By names.
type UsageScope struct {
	Project      string
	Since, Until time.Time
	By           string
}

func (scope UsageScope) args() []any {
	start, end := "", "9"
	if !scope.Since.IsZero() {
		start = scope.Since.UTC().Format(stampLayout)
	}
	if !scope.Until.IsZero() {
		end = scope.Until.UTC().Format(stampLayout)
	}
	return []any{scope.Project, start, end}
}

// An archived item keeps its title and project in its lifetime. A question on
// the side is charged to its parent even before the question goes away.
func (scope UsageScope) grouped() string {
	columns := usageGroups[scope.By]
	return `WITH calls AS (
 SELECT coalesce(u.task_id,f.origin_conversation,u.conversation_id) item, u.provider,u.model,u.account,
 iif(f.origin_conversation IS NULL,u.role,'side') role,u.recorded_at,u.input,u.cached_input,u.cache_write,u.output,u.host_cli
 FROM usage u LEFT JOIN side_questions q ON q.conversation_id=u.conversation_id LEFT JOIN forks f ON f.conversation_id=q.conversation_id
 WHERE u.recorded_at>=?2 AND u.recorded_at<?3
 UNION ALL ` + archivedUsage + ` WHERE a.item IN (SELECT i.id FROM item_lifetimes i WHERE ` + archiveScope + `)),
 grouped(key,group_provider,kind,title,repo,archived,provider,model,input,cached_input,cache_write,output,host_cli) AS (
 SELECT ` + columns + `,i.archived_at IS NOT NULL,u.provider,u.model,u.input,u.cached_input,u.cache_write,u.output,u.host_cli
 FROM calls u JOIN item_lifetimes i ON i.id=u.item
 LEFT JOIN tasks t ON t.id=i.id LEFT JOIN conversations c ON c.id=i.id
 WHERE (?1='' OR coalesce(t.repo,c.repo,i.repo)=?1) AND u.recorded_at>=?2 AND u.recorded_at<?3)
`
}

// UsageReport sums the calls of a scope. Dates come newest first, the rest by input, largest first.
func (s *Store) UsageReport(scope UsageScope, priced bool) (UsageReport, error) {
	// Keep the price breakdown and the displayed totals on the same snapshot.
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return UsageReport{}, err
	}
	defer tx.Rollback()
	query, args := scope.grouped(), scope.args()
	order := "sum(input) DESC,key"
	if scope.By == "date" {
		order = "key DESC"
	}
	query += `SELECT key,group_provider,kind,max(title),max(repo),max(archived) AND kind<>'',` + usageTotals + `,(SELECT ` + usageTotals + ` FROM grouped)
FROM grouped GROUP BY key,group_provider,kind ORDER BY ` + order + ` LIMIT 500`
	var report UsageReport
	report.Rows, err = readRows(tx, query, func(r *sql.Rows, u *UsageRow) error {
		return r.Scan(&u.Key, &u.Provider, &u.Kind, &u.Title, &u.Repo, &u.Archived, &u.Usage, &report.Total)
	}, args...)
	if err == nil && priced {
		report.Calls, err = readRows(tx, scope.grouped()+"SELECT key,group_provider,kind,"+modelCalls+" FROM grouped GROUP BY key,group_provider,kind,"+byModelCalls, scanModelCalls, args...)
	}
	return report, err
}

// ModelCalls are calls of one model that told the same counts, so that a price covers all of them or none.
type ModelCalls struct {
	// Key and Group are those of the row of the report, its provider in Group.
	Key, Group, Kind string
	Provider, Model  string
	Calls            int64
	Usage            codex.Usage
}

const modelCalls = `provider,model,count(*),input IS NOT NULL,output IS NOT NULL,cached_input IS NOT NULL,cache_write IS NOT NULL,
 coalesce(sum(input),0),coalesce(sum(output),0),coalesce(sum(cached_input),0),coalesce(sum(cache_write),0)`
const byModelCalls = `provider,model,input IS NULL,output IS NULL,cached_input IS NULL,cache_write IS NULL`

func scanModelCalls(r *sql.Rows, c *ModelCalls) error {
	u := &c.Usage
	return r.Scan(&c.Key, &c.Group, &c.Kind, &c.Provider, &c.Model, &c.Calls, &u.Known.Input, &u.Known.Output, &u.Known.CachedInput, &u.Known.CacheWrite,
		&u.Input, &u.Output, &u.CachedInput, &u.CacheWrite)
}

// ConversationCalls is every call of a conversation and of the questions on its side.
func (s *Store) ConversationCalls(id string) ([]ModelCalls, error) {
	return readRows(s.db, "SELECT '','','',"+modelCalls+` FROM usage
 WHERE conversation_id=?1 OR conversation_id IN (`+sidesOf+`) GROUP BY `+byModelCalls, scanModelCalls, id)
}

func (s *Store) TaskUsage(id string) ([]UsageRow, error) {
	return readRows(s.db, "SELECT provider,model,"+usageTotals+" FROM usage WHERE task_id=? GROUP BY provider,model", func(row *sql.Rows, u *UsageRow) error {
		return row.Scan(&u.Provider, &u.Key, &u.Usage)
	}, id)
}
