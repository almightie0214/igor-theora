package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func readingTimeRows(t *testing.T) []consoleRow {
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, 10, day, hour, minute, 0, 0, time.FixedZone("test", 9*60*60))
	}
	turns := []store.DesignTurn{
		{ID: 1, Text: "pending", CreatedAt: at(13, 23, 58)},
		{ID: 2, Text: "old failure", CreatedAt: at(13, 23, 59), Error: "failed"},
		{ID: 3, Text: "next day", CreatedAt: at(14, 0, 0), Answer: "done", AnsweredAt: at(14, 0, 1)},
		{ID: 4, Text: "stop", CreatedAt: at(14, 0, 2), Error: "사용자가 생성을 정지했습니다.", AnsweredAt: at(14, 0, 3)},
	}
	rows := []consoleRow{}
	for _, turn := range turns {
		row, err := designTurnRow(turn, false)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestConsoleDesignReadingTimes(t *testing.T) {
	body, err := json.Marshal(readingTimeRows(t))
	if err != nil {
		t.Fatal(err)
	}
	var rows []consoleRow
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows[:2] {
		if row["answered_at"] != "0001-01-01T00:00:00Z" {
			t.Fatalf("missing answer time API representation: %v", row)
		}
	}
}

func TestConsoleDesignDateRows(t *testing.T) {
	body, err := json.Marshal(readingTimeRows(t))
	if err != nil {
		t.Fatal(err)
	}
	runDesignJS(t, "process.env.TZ='Asia/Seoul';\n"+designStreamScript(t)+`
 detail.turns=`+string(body)+`;await draw();
 const days=[...new Set(detail.turns.map(t=>{const d=new Date(t.created_at);return d.getFullYear()+'-'+String(d.getMonth()+1).padStart(2,'0')+'-'+String(d.getDate()).padStart(2,'0');}))];
 assert.deepEqual(days,['2026-10-13','2026-10-14']);assert.deepEqual(root.querySelectorAll('.design-date').map(n=>n.textContent),days);
 for(const id of [1,2])assert.equal(root.querySelector('[data-message="'+id+':answer"]').querySelector('time'),null);
 assert.equal(root.querySelectorAll('time').some(n=>n.getAttribute('datetime').startsWith('0001')),false);
 detail.turns=[{id:9,text:'invalid time',answer:'done',created_at:'<img src=x onerror="bad()">',answered_at:'" onclick="bad()'}];await draw();assert.equal(root.querySelectorAll('time').length,0);assert.equal(root.querySelector('img'),null);
 console.log('PASS serialized API zero times do not change local date state or invent answer clocks');
 }`)
}
