package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type UsageTotals struct {
	Unknown           int64    `json:"unknown"`
	Subscriptions     int64    `json:"subscriptions"`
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

// input counts cache hits and cache writes; new_input is what is left of it.
const usageTotals = `json_object(
 'calls', count(*),
 'unknown', count(*) FILTER (WHERE input IS NULL OR output IS NULL),
 'subscriptions',count(*) FILTER (WHERE provider IN ('agy','grok-cli','claude-cli','codex-cli')),
 'host_cli',count(*) FILTER (WHERE provider='claude-cli'),
 'cli',count(*) FILTER (WHERE provider IN ('agy','grok-cli','claude-cli','codex-cli') OR provider LIKE 'acp:%'),
 'input', coalesce(sum(input),0),
 'new_input', coalesce(sum(input - coalesce(cached_input,0) - coalesce(cache_write,0)),0),
 'cached_input', coalesce(sum(cached_input),0),
 'cache_write', coalesce(sum(cache_write),0),
 'output', coalesce(sum(output),0),
 'cache_percent', 100.0 * sum(cached_input) / nullif(sum(input) FILTER (WHERE cached_input IS NOT NULL),0),
 'cache_unknown', count(*) - count(cached_input),
 'cache_write_unknown', count(*) - count(cache_write))`

const taskTotals = `(SELECT ` + usageTotals + ` FROM usage WHERE task_id=t.id)`
const roundTotals = `(SELECT ` + usageTotals + ` FROM usage WHERE task_id=r.task_id AND round=r.number)`
const pieceTotals = `(SELECT ` + usageTotals + ` FROM usage WHERE task_id=p.task_id AND piece_id=p.id)`
const sessionTotals = `(SELECT ` + usageTotals + ` FROM usage WHERE session_id=s.id)`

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
	Rows  []UsageRow  `json:"rows"`
	Total UsageTotals `json:"total"`
}

// usageGroups holds, per grouping, the key and the columns shown beside it.
var usageGroups = map[string]string{
	"provider": "u.provider,'','','',''",
	"model":    "u.model,u.provider,'','',''",
	"account":  "u.account,u.provider,'','',''",
	"role":     "iif(i.id<>coalesce(u.task_id,u.conversation_id),'side',u.role),'','','',''", // as RemoveSide leaves it
	"owner":    "i.id,'',iif(u.task_id IS NULL,'conversation','task'),coalesce(t.spec->>'title',c.title,i.title,''),coalesce(t.repo,c.repo,i.repo,'')",
	"date":     "date(u.recorded_at,'localtime'),'','','',''",
}

// ErrUsageGroup reports a grouping the usage report does not know.
var ErrUsageGroup = errors.New("unknown usage grouping")

// UsageReport sums the calls of a project from a time until another, zero for no end, grouped as by names. Dates group
// newest first, the rest by input, largest first. An archived item is known by what its lifetime keeps of it, and what a
// question on the side took counts for its conversation.
func (s *Store) UsageReport(project string, since, until time.Time, by string) (UsageReport, error) {
	columns, ok := usageGroups[by]
	if !ok {
		return UsageReport{}, ErrUsageGroup
	}
	order := "sum(input) DESC,key"
	if by == "date" {
		order = "key DESC"
	}
	start, end := "", "9"
	if !since.IsZero() {
		start = since.UTC().Format(stampLayout)
	}
	if !until.IsZero() {
		end = until.UTC().Format(stampLayout)
	}
	query := `WITH grouped(key,group_provider,kind,title,repo,archived,provider,input,cached_input,cache_write,output) AS (
 SELECT ` + columns + `,i.archived_at IS NOT NULL,u.provider,u.input,u.cached_input,u.cache_write,u.output
 FROM usage u JOIN item_lifetimes i ON i.id=coalesce(u.task_id,(SELECT f.origin_conversation FROM forks f JOIN side_questions USING(conversation_id) WHERE conversation_id=u.conversation_id),u.conversation_id)
 LEFT JOIN tasks t ON t.id=i.id LEFT JOIN conversations c ON c.id=i.id
 WHERE (?1='' OR coalesce(t.repo,c.repo,i.repo)=?1) AND u.recorded_at>=?2 AND u.recorded_at<?3)
SELECT key,group_provider,kind,max(title),max(repo),max(archived) AND kind<>'',` + usageTotals + `,(SELECT ` + usageTotals + ` FROM grouped)
FROM grouped GROUP BY key,group_provider,kind ORDER BY ` + order + ` LIMIT 500`
	var report UsageReport
	var err error
	report.Rows, err = readRows(s.db, query, func(r *sql.Rows, u *UsageRow) error {
		return r.Scan(&u.Key, &u.Provider, &u.Kind, &u.Title, &u.Repo, &u.Archived, &u.Usage, &report.Total)
	}, project, start, end)
	return report, err
}

func (s *Store) TaskUsage(id string) ([]UsageRow, error) {
	return readRows(s.db, "SELECT provider,model,"+usageTotals+" FROM usage WHERE task_id=? GROUP BY provider,model", func(row *sql.Rows, u *UsageRow) error {
		return row.Scan(&u.Provider, &u.Key, &u.Usage)
	}, id)
}
