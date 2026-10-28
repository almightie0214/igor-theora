package engine

import (
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func checkReviewDelivery(t *testing.T, f *fixture, turn store.DesignTurn) {
	before, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
	found := false
	for _, d := range before {
		if d.ID == turn.ID {
			found = true
			if d.Delivery != "done" || d.Answer == "" || d.AnsweredAt.IsZero() {
				t.Fatalf("completed review before Open: %+v", d)
			}
		}
	}
	if !found {
		t.Fatal("review missing", before)
	}
	other, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer other.Close()
	after, err := other.DesignDeliveries(f.ctx, turn.ChatID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("review projection changed on Open", before, after, err)
	}
}

func checkRegistrationContext(t *testing.T, f *fixture, turn, row store.DesignTurn) {
	if row.DisplayAnswer() != row.Answer+"\n\n"+row.Notice {
		t.Fatal(row)
	}
	_, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	designOK(t, err)
	packet := chatPacket(t, f, turn)
	requireText(t, packet+assistantConversation(turns, 0, "Theora", store.DesignChat{}), row.Answer, "依頼した設計者の回答")
	if strings.Contains(packet, row.Notice) || strings.Contains(packet, "검토를 시작합니다") {
		t.Fatal("registration notice in context", packet)
	}
}
