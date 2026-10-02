package studio

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestRunLogProviderFrameCommitToSubscriberLatency(t *testing.T) {
	_, s := openJournal(t, t.TempDir()+"/latency.sqlite")
	command := manifestFixture(t, s)
	manifest, err := admitSessionFixture(s, t.Context(), command)
	if err != nil {
		t.Fatal(err)
	}
	subscription, _, err := s.SubscribeProjectRunLog(t.Context(), command.Lane.Room.Project, 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { subscription.Cancel(); subscription.Wait() }()
	latencies := make([]time.Duration, 0, 50)
	for sample := range 50 {
		latencies = append(latencies, measureProviderFramePublication(t, s, subscription, command.Lane, manifest.ID, sample))
	}
	p50, p95 := durationPercentile(latencies, 50), durationPercentile(latencies, 95)
	t.Logf("samples=%d provider_frame_to_committed_subscriber_p50=%s p95=%s", len(latencies), p50, p95)
}

func measureProviderFramePublication(t *testing.T, s *Store, subscription *RunLogSubscription, lane LaneRef, run AgentRunID, sample int) time.Duration {
	t.Helper()
	request := codecRequest()
	request.ID = fmt.Sprintf("latency-invocation-%d", sample)
	response := fmt.Sprintf("latency-response-%d", sample)
	parser := startPublicParser(t, request, s.runLogPublicSink(t.Context(), lane, run, fmt.Sprintf("latency-dispatch-%d", sample)))
	maxRaw, maxStaging := 0, 0
	feedBurstFrame(t, parser, fmt.Sprintf(`{"type":"response.created","response":{"id":%q,"status":"in_progress"}}`, response), &maxRaw, &maxStaging)
	feedBurstFrame(t, parser, `{"type":"response.output_item.added","output_index":0,"item":{"id":"m","type":"message","phase":"commentary"}}`, &maxRaw, &maxStaging)
	feedBurstFrame(t, parser, `{"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"m","delta":"visible"}`, &maxRaw, &maxStaging)
	started := time.Now()
	feedBurstFrame(t, parser, `{"type":"response.output_item.done","output_index":0,"item":{"id":"m","type":"message","phase":"commentary","status":"completed","content":[{"type":"output_text","text":"visible"}]}}`, &maxRaw, &maxStaging)
	feedBurstFrame(t, parser, `{"type":"response.output_item.added","output_index":1,"item":{"id":"f","type":"function_call","call_id":"c","name":"workspace_read","arguments":""}}`, &maxRaw, &maxStaging)
	feedBurstFrame(t, parser, `{"type":"response.output_item.done","output_index":1,"item":{"id":"f","type":"function_call","status":"completed","call_id":"c","name":"workspace_read","arguments":"{\"path\":\"x\"}"}}`, &maxRaw, &maxStaging)
	for received := 0; received < 2; received++ {
		select {
		case publication := <-subscription.Events():
			if publication.CatchUpRequired {
				t.Fatal("latency subscriber overflowed")
			}
		case <-time.After(time.Second):
			t.Fatal("latency publication timeout")
		}
	}
	latency := time.Since(started)
	feedBurstFrame(t, parser, fmt.Sprintf(`{"type":"response.completed","response":{"id":%q,"status":"completed"}}`, response), &maxRaw, &maxStaging)
	if publication := <-subscription.Events(); publication.CatchUpRequired {
		t.Fatal("terminal publication overflowed")
	}
	if _, err := parser.Finish(); err != nil {
		t.Fatal(err)
	}
	return latency
}

func durationPercentile(values []time.Duration, percentile int) time.Duration {
	ordered := slices.Clone(values)
	slices.Sort(ordered)
	index := (percentile*len(ordered) + 99) / 100
	return ordered[index-1]
}
