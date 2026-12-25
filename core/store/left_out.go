package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// LeftOut names what the person kept out of a conversation when they began it: LeftMemory, LeftSkills, or an MCP server
// after LeftServer.
type LeftOut []string

const (
	LeftMemory = "memory" // of the person and of the project
	LeftSkills = "skills" // and plugins
	LeftServer = "mcp:"
)

func (l LeftOut) Has(name string) bool { return slices.Contains(l, name) }

func (l LeftOut) write(tx *sql.Tx, conversation string) error {
	if len(l) == 0 {
		return nil
	}
	_, err := tx.Exec("INSERT INTO left_out(conversation_id,names) VALUES(?,?)", conversation, jsonText{l})
	return err
}

// LeftOut reads what a conversation goes without.
func (s *Store) LeftOut(conversation string) (left LeftOut, err error) {
	var names []byte
	err = s.db.QueryRow("SELECT names FROM left_out WHERE conversation_id=?", conversation).Scan(&names)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return left, json.Unmarshal(names, &left)
}
