package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

type UsageTotals struct {
	Input       int64  `json:"input"`
	CachedInput *int64 `json:"cached_input"`
	Output      int64  `json:"output"`
}

type UsageRow struct {
	UsageTotals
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

// Aggregate reported cache hits only when every member supplied a value.
const usageSums = `sum(input) AS input, CASE WHEN count(cached_input)=count(*) THEN sum(cached_input) END AS cached_input, sum(output) AS output`

const usageReportQuery = `WITH detail AS (
 SELECT u.task_id, u.conversation_id, u.role, u.provider, u.model, u.account, ` + usageSums + `, max(u.recorded_at) AS last_at
 FROM usage u LEFT JOIN tasks t ON t.id=u.task_id LEFT JOIN conversations c ON c.id=u.conversation_id
 WHERE (?1='' OR coalesce(t.repo,c.repo)=?1) AND u.recorded_at>=?2
 GROUP BY u.task_id,u.conversation_id,u.role,u.provider,u.model,u.account
), owners AS (
 SELECT task_id,conversation_id, ` + usageSums + `, max(last_at) AS last_at,
 json_group_array(json_object('role',role,'provider',provider,'model',model,'account',account,
 'input',input,'cached_input',cached_input,'output',output) ORDER BY role,provider,model,account) AS details
 FROM detail GROUP BY task_id,conversation_id
)
SELECT iif(o.task_id IS NULL,'conversation','task'),coalesce(o.task_id,o.conversation_id),
 coalesce(json_extract(t.spec,'$.outcome'),c.title,''),coalesce(t.repo,c.repo),input,cached_input,output,last_at,details,
 sum(input) OVER all_rows, CASE WHEN count(cached_input) OVER all_rows=count(*) OVER all_rows THEN sum(cached_input) OVER all_rows END,
 sum(output) OVER all_rows
FROM owners o LEFT JOIN tasks t ON t.id=o.task_id LEFT JOIN conversations c ON c.id=o.conversation_id
WINDOW all_rows AS () ORDER BY last_at DESC,o.task_id,o.conversation_id LIMIT 200`

func (s *Store) UsageReport(project string, since time.Time) (UsageReport, error) {
	var start string
	if !since.IsZero() {
		start = since.UTC().Format(stampLayout)
	}
	report := UsageReport{Total: UsageTotals{CachedInput: new(int64)}}
	total := &report.Total
	rows, err := readRows(s.db, project, usageReportQuery, func(r *sql.Rows, u *UsageRow) error {
		var details string
		err := r.Scan(&u.Kind, &u.ID, &u.Title, &u.Repo, &u.Input, &u.CachedInput, &u.Output, &u.LastAt, &details, &total.Input, &total.CachedInput, &total.Output)
		u.Details = json.RawMessage(details)
		u.Title, _, _ = strings.Cut(u.Title, "\n")
		u.Title = strings.TrimSuffix(u.Title, "\r")
		return err
	}, start)
	report.Rows = rows
	return report, err
}
