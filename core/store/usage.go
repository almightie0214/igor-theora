package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

type UsageTotals struct {
	NewInput     int64    `json:"new_input"`
	CachedInput  int64    `json:"cached_input"`
	Output       int64    `json:"output"`
	CachePercent *float64 `json:"cache_percent"`
	CacheUnknown int64    `json:"cache_unknown"`
}

func (u *UsageTotals) Scan(value any) error {
	var data sql.NullString
	if err := data.Scan(value); err != nil {
		return err
	}
	return json.Unmarshal([]byte(data.String), u)
}

const usageTotals = `json_object(
 'new_input', coalesce(sum(input - coalesce(cached_input,0)),0),
 'cached_input', coalesce(sum(cached_input),0),
 'output', coalesce(sum(output),0),
 'cache_percent', 100.0 * sum(cached_input) / nullif(sum(input) FILTER (WHERE cached_input IS NOT NULL),0),
 'cache_unknown', count(*) - count(cached_input))`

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

type UsageRow struct {
	Usage   UsageTotals     `json:"usage"`
	Kind    string          `json:"kind"`
	ID      string          `json:"id"`
	Title   string          `json:"title"`
	Repo    string          `json:"repo"`
	LastAt  string          `json:"last_at"`
	Details json.RawMessage `json:"details"`
}

type UsageReport struct {
	Rows  []UsageRow  `json:"rows"`
	Total UsageTotals `json:"total"`
}

const usageReportQuery = `WITH filtered AS (
 SELECT iif(u.task_id IS NULL,'conversation','task') kind, coalesce(u.task_id,u.conversation_id) id,
 coalesce(t.repo,c.repo) repo,coalesce(json_extract(t.spec,'$.outcome'),c.title,'') title,
 u.role,u.provider,u.model,u.account,u.input,u.cached_input,u.output,u.recorded_at
 FROM usage u LEFT JOIN tasks t ON t.id=u.task_id LEFT JOIN conversations c ON c.id=u.conversation_id
 WHERE (?1='' OR coalesce(t.repo,c.repo)=?1) AND u.recorded_at>=?2
), owners AS (
 SELECT kind,id,repo,title,` + usageTotals + ` AS totals,max(recorded_at) AS last_at
 FROM filtered GROUP BY kind,id ORDER BY last_at DESC,kind,id LIMIT 200
), detail AS (
 SELECT kind,id,role,provider,model,account,` + usageTotals + ` AS totals
 FROM filtered JOIN owners USING(kind,id) GROUP BY kind,id,role,provider,model,account
)
SELECT o.kind,o.id,o.title,o.repo,o.totals,o.last_at,
 json_group_array(json_object('role',role,'provider',provider,'model',model,'account',account,
 'usage',json(d.totals)) ORDER BY role,provider,model,account),
 (SELECT ` + usageTotals + ` FROM filtered)
FROM owners o JOIN detail d USING(kind,id) GROUP BY o.kind,o.id ORDER BY o.last_at DESC,o.kind,o.id`

func (s *Store) UsageReport(project string, since time.Time) (UsageReport, error) {
	var start string
	if !since.IsZero() {
		start = since.UTC().Format(stampLayout)
	}
	var report UsageReport
	rows, err := readRows(s.db, usageReportQuery, func(r *sql.Rows, u *UsageRow) error {
		var details string
		err := r.Scan(&u.Kind, &u.ID, &u.Title, &u.Repo, &u.Usage, &u.LastAt, &details, &report.Total)
		u.Details = json.RawMessage(details)
		u.Title, _, _ = strings.Cut(u.Title, "\n")
		u.Title = strings.TrimSuffix(u.Title, "\r")
		return err
	}, project, start)
	report.Rows = rows
	return report, err
}
