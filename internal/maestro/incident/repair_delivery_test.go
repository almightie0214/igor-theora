package incident

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type repairDeliveryPeer struct {
	*conflictPeer
	store               *ConflictIncidents
	mu                  sync.Mutex
	command             *flow.ConflictRepairCommand
	receipt             flow.ConflictRepairReceipt
	calls, applications int
	lose, corrupt       bool
}

func (p *repairDeliveryPeer) ApplyConflictRepair(ctx context.Context, c flow.ConflictRepairCommand) (flow.ConflictRepairReceipt, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// This read would deadlock if the sender held its writer across a peer call.
	sealed, err := p.store.QueryRepair(ctx, c.Project, c.Notification)
	if err != nil || !reflect.DeepEqual(sealed.Command, c) {
		return flow.ConflictRepairReceipt{}, errors.New("command not durably sealed before delivery")
	}
	p.calls++
	if p.command != nil && !reflect.DeepEqual(*p.command, c) {
		return flow.ConflictRepairReceipt{}, flow.ErrIdempotencyConflict
	}
	if p.command == nil {
		p.command = &c
		p.applications++
		p.receipt = flow.ConflictRepairReceipt{Notification: c.Notification, Action: c.Action, Revision: c.ExpectedRevision, Nodes: []flow.NodeID{"fix", "prepare", "gate", "review", "publish"}}
		p.receipt.Revision.Revision++
		p.conflictPeer.mu.Lock()
		p.conflictPeer.revision = p.receipt.Revision
		p.conflictPeer.mu.Unlock()
	}
	if p.lose {
		p.lose = false
		return flow.ConflictRepairReceipt{}, errors.New("response lost after apply")
	}
	r := p.receipt
	if p.corrupt {
		r.Notification = "other-source"
	}
	return r, nil
}

func TestRepairDeliveryLostResponseReopenUsesExactCommand(t *testing.T) {
	ctx := context.Background()
	s, peer, assessment, _ := repairFixture(t)
	delivery := &repairDeliveryPeer{conflictPeer: peer, store: s, lose: true}
	if _, err := s.DeliverRepair(ctx, delivery, "p", "source", assessment); err == nil {
		t.Fatal("lost response hidden")
	}
	before, err := s.QueryRepair(ctx, "p", "source")
	if err != nil || before.Receipt != nil {
		t.Fatal(before, err)
	}
	s, _ = reopenIncidentDatabase(t, s.db)
	delivery.store = s
	// Fresh assessment is deliberately absent after owner graph advancement.
	first, err := s.DeliverRepair(ctx, delivery, "p", "source", RepairAssessment{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.DeliverRepair(ctx, delivery, "p", "source", RepairAssessment{})
	if err != nil || !reflect.DeepEqual(first, second) || delivery.calls != 2 || delivery.applications != 1 {
		t.Fatal(second, err, delivery.calls)
	}
	after, err := s.QueryRepair(ctx, "p", "source")
	if err != nil || !reflect.DeepEqual(before.Command, after.Command) || after.Receipt == nil {
		t.Fatal(after, err)
	}
	if _, err := s.QueryRepair(ctx, "other-project", "source"); !errors.Is(err, flow.ErrNotFound) {
		t.Fatal("Project scope escaped", err)
	}
}

func TestRepairDeliveryReceiptPersistenceFailure(t *testing.T) {
	ctx := context.Background()
	s, peer, assessment, _ := repairFixture(t)
	delivery := &repairDeliveryPeer{conflictPeer: peer, store: s}
	_, err := s.db.Exec(`CREATE TRIGGER fail_repair_receipt BEFORE UPDATE ON maestro_conflict_repairs BEGIN SELECT RAISE(ABORT,'receipt write failed'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeliverRepair(ctx, delivery, "p", "source", assessment); err == nil {
		t.Fatal("receipt persistence failure hidden")
	}
	stored, err := s.QueryRepair(ctx, "p", "source")
	if err != nil || stored.Receipt != nil || delivery.applications != 1 {
		t.Fatal(stored, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_repair_receipt`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeliverRepair(ctx, delivery, "p", "source", RepairAssessment{}); err != nil {
		t.Fatal(err)
	}
	if delivery.applications != 1 {
		t.Fatal("repair applied twice")
	}
}

func TestRepairDeliveryRejectsReceiptAndCommandCorruption(t *testing.T) {
	ctx := context.Background()
	s, peer, assessment, _ := repairFixture(t)
	delivery := &repairDeliveryPeer{conflictPeer: peer, store: s, corrupt: true}
	if _, err := s.DeliverRepair(ctx, delivery, "p", "source", assessment); !errors.Is(err, ErrConflictIncident) {
		t.Fatal(err)
	}
	stored, err := s.QueryRepair(ctx, "p", "source")
	if err != nil || stored.Receipt != nil {
		t.Fatal(stored, err)
	}
	delivery.corrupt = false
	if _, err := s.DeliverRepair(ctx, delivery, "p", "source", RepairAssessment{}); err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`UPDATE maestro_conflict_repairs SET command=json_set(command,'$.ExpectedHead','tampered')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.QueryRepair(ctx, "p", "source"); !errors.Is(err, ErrConflictIncident) {
		t.Fatal("corrupt sealed request accepted", err)
	}
}

func TestRepairDeliveryConcurrentSingleApplication(t *testing.T) {
	ctx := context.Background()
	s, peer, assessment, _ := repairFixture(t)
	delivery := &repairDeliveryPeer{conflictPeer: peer, store: s}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := s.DeliverRepair(ctx, delivery, "p", "source", assessment); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if delivery.applications != 1 {
		t.Fatal("duplicate repair application", delivery.applications)
	}
}
