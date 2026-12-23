package store

import "database/sql"

type RunFolders struct {
	ID, Run, Workspace, Reason string
}

func (s *Store) RunFolders() ([]RunFolders, error) {
	return readRows(s.db, "SELECT id,run_dir,coalesce(workspace,''),coalesce(end_reason,'') FROM tasks WHERE run_dir IS NOT NULL", func(r *sql.Rows, f *RunFolders) error {
		return r.Scan(&f.ID, &f.Run, &f.Workspace, &f.Reason)
	})
}

// DeadRuns lists Tasks recorded as running whose process is gone, except those whose landing is not settled.
func (s *Store) DeadRuns() ([]string, error) {
	ids, err := readRows(s.db, "SELECT id FROM tasks JOIN item_lifetimes USING(id) WHERE tasks.status IN ('running','landing') AND NOT landing_pending",
		func(r *sql.Rows, id *string) error { return r.Scan(id) })
	if err != nil {
		return nil, err
	}
	dead := ids[:0]
	for _, id := range ids {
		running, err := s.Running(id)
		if err != nil {
			return nil, err
		}
		if !running {
			dead = append(dead, id)
		}
	}
	return dead, nil
}
