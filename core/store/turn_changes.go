package store

// Changed is what a conversation did to its files since it began: the lines, how many files, and the names of the first two.
type Changed struct {
	Added   int      `json:"added"`
	Deleted int      `json:"deleted"`
	Files   int      `json:"files"`
	Names   []string `json:"names"`
}

// TurnLeft adds to the row the last turn left the branch it ended on and, when the turn may have changed files, what the conversation changed so far.
func (s *Store) TurnLeft(id, branch string, changed *Changed) error {
	left := map[string]any{"branch": branch}
	if changed != nil {
		left["changed"] = changed
	}
	_, err := s.exec("UPDATE events SET data=json_patch(data,?) WHERE id=(SELECT max(id) FROM events WHERE conversation_id=? AND role='done')", jsonText{left}, id)
	return err
}
