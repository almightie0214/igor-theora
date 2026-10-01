package studio

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"
)

type RoomID string
type LaneID string

// RoomRef binds a Studio-generated identity to its authenticated project scope.
type RoomRef struct {
	Project string
	ID      RoomID
}

// LaneRef must be supplied from trusted admission, never from model arguments.
// RoleRevision is the immutable Crew role contract reference at Lane creation.
type LaneRef struct {
	Room         RoomRef
	ID           LaneID
	Agent        string
	RoleRevision string
}

func validKey(s string) bool {
	return len(s) <= 256 && validIdentityText(s)
}

// Flow owns WorkUnit identities, including recovery ancestry. Studio preserves
// their exact text; its local key length limit does not constrain those identities.
func validIdentityText(s string) bool {
	return s != "" && utf8.ValidString(s) && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n")
}

func newID(prefix string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b[:]), nil
}

func (s *Store) CreateRoom(ctx context.Context, project, command string) (out RoomRef, err error) {
	if !validKey(project) || !validKey(command) {
		return out, errors.New("invalid Room command")
	}
	out.Project = project
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		e := tx.QueryRowContext(ctx, `SELECT id FROM studio_rooms WHERE project=? AND command=?`, project, command).Scan(&out.ID)
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		id, e := newID("room-")
		if e != nil {
			return e
		}
		out.ID = RoomID(id)
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_rooms VALUES(?,?,?)`, id, project, command)
		return e
	})
	if err != nil {
		return RoomRef{}, err
	}
	return out, nil
}

func (s *Store) CreateLane(ctx context.Context, room RoomRef, agent, roleRevision, command string) (out LaneRef, err error) {
	if !validKey(agent) || !validKey(roleRevision) || !validKey(command) {
		return out, errors.New("invalid Lane command")
	}
	out = LaneRef{Room: room, Agent: agent, RoleRevision: roleRevision}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var found string
		if e := tx.QueryRowContext(ctx, `SELECT id FROM studio_rooms WHERE id=? AND project=?`, room.ID, room.Project).Scan(&found); e != nil {
			return e
		}
		var oldAgent, oldRole string
		e := tx.QueryRowContext(ctx, `SELECT id,agent,role_revision FROM studio_lanes WHERE room=? AND command=?`, room.ID, command).Scan(&out.ID, &oldAgent, &oldRole)
		if e == nil {
			if oldAgent != agent || oldRole != roleRevision {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		id, e := newID("lane-")
		if e != nil {
			return e
		}
		out.ID = LaneID(id)
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_lanes VALUES(?,?,?,?,?)`, id, room.ID, agent, roleRevision, command)
		return e
	})
	if err != nil {
		return LaneRef{}, err
	}
	return out, nil
}

func checkLane(ctx context.Context, tx *sql.Tx, lane LaneRef) error {
	var id string
	return tx.QueryRowContext(ctx, `SELECT l.id FROM studio_lanes l JOIN studio_rooms r ON r.id=l.room
 WHERE l.id=? AND r.id=? AND r.project=? AND l.agent=? AND l.role_revision=?`,
		lane.ID, lane.Room.ID, lane.Room.Project, lane.Agent, lane.RoleRevision).Scan(&id)
}
