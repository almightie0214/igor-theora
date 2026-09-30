package studio

import (
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func BenchmarkRunLogJournalSparseBurst(b *testing.B) {
	b.Run("sparse_commit", func(b *testing.B) {
		s, lane, run := runLogBenchmarkFixture(b)
		var sequence atomic.Uint64
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			i := sequence.Add(1)
			if _, err := s.appendRunLogBatch(b.Context(), lane, run, fmt.Sprintf("dispatch-%d", i), publicBatch(fmt.Sprintf("invocation-%d", i), "item", fmt.Sprintf("event-%d", i), "sparse")); err != nil {
				b.Fatal(err)
			}
		}
		b.StopTimer()
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(sequence.Load()), "commit-ns/op")
	})

	b.Run("burst_writer_contention", func(b *testing.B) {
		s, lane, run := runLogBenchmarkFixture(b)
		var sequence atomic.Uint64
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				i := sequence.Add(1)
				if _, err := s.appendRunLogBatch(b.Context(), lane, run, fmt.Sprintf("dispatch-%d", i), publicBatch(fmt.Sprintf("invocation-%d", i), "item", fmt.Sprintf("event-%d", i), "burst")); err != nil {
					b.Error(err)
					return
				}
			}
		})
		b.StopTimer()
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(sequence.Load()), "writer-contention-ns/op")
	})

	b.Run("enqueue_and_retained_bytes", func(b *testing.B) {
		s, lane, run := runLogBenchmarkFixture(b)
		subscription, _, err := s.SubscribeProjectRunLog(b.Context(), lane.Room.Project, 64<<10)
		if err != nil {
			b.Fatal(err)
		}
		defer subscription.Cancel()
		batch := RunLogBatch{Run: run, Dispatch: "dispatch", Target: "item", TargetID: "item", Constituents: []string{"event"}, Observations: publicBatch("invocation", "item", "event", "12345678901234567890123456789012"), bytes: 32}
		var sequence int64
		b.ResetTimer()
		for b.Loop() {
			sequence++
			batch.Sequence = sequence
			subscription.enqueue(batch)
		}
		b.StopTimer()
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(sequence), "enqueue-ns/op")
		b.ReportMetric(float64(subscription.MaxRetainedBytes()), "retained-B")
	})
}

func BenchmarkRunLogOneMiBDirectReplay(b *testing.B) {
	s, lane, run := runLogBenchmarkFixture(b)
	slow, _, err := s.SubscribeProjectRunLog(b.Context(), lane.Room.Project, MaxRunLogBatchBytes-1)
	if err != nil {
		b.Fatal(err)
	}
	batch, err := s.appendRunLogBatch(b.Context(), lane, run, "large-dispatch", exactOneMiBPublicBatch(b))
	if err != nil {
		b.Fatal(err)
	}
	publication := <-slow.Events()
	slow.Wait()
	if !publication.CatchUpRequired || slow.MaxRetainedBytes() != 0 {
		b.Fatal("large event entered the live queue", publication, slow.MaxRetainedBytes())
	}
	b.ReportAllocs()
	b.SetBytes(MaxRunLogBatchBytes)
	b.ResetTimer()
	for b.Loop() {
		replay, err := s.ReplayRunLog(b.Context(), lane, run, 0, batch.Sequence, MaxRunLogBatchBytes)
		if err != nil || len(replay) != 1 {
			b.Fatal(err, len(replay))
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(slow.MaxRetainedBytes()), "live-queue-B")
	b.ReportMetric(MaxRunLogBatchBytes, "replay-B")
}

func runLogBenchmarkFixture(b *testing.B) (*Store, LaneRef, AgentRunID) {
	_, store := openJournal(b, filepath.Join(b.TempDir(), "benchmark.sqlite"))
	command := manifestFixture(b, store)
	manifest, err := admitSessionFixture(store, b.Context(), command)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(store.Shutdown)
	return store, command.Lane, manifest.ID
}
