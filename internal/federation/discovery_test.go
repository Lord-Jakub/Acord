package federation

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
)

func TestDiscoveryQueueDeduplicatesAndDropsNewestAtCapacity(t *testing.T) {
	q := NewDiscoveryDialQueue()
	if !q.Enqueue(serverdescriptor.Descriptor{ServerID: "peer-0"}) {
		t.Fatal("failed to enqueue first peer")
	}
	if q.Enqueue(serverdescriptor.Descriptor{ServerID: "peer-0"}) {
		t.Fatal("enqueued duplicate peer")
	}
	for i := 1; i < DiscoveryQueueCapacity; i++ {
		if !q.Enqueue(serverdescriptor.Descriptor{ServerID: fmt.Sprintf("peer-%d", i)}) {
			t.Fatalf("failed to enqueue candidate %d", i)
		}
	}
	if q.Enqueue(serverdescriptor.Descriptor{ServerID: "newest"}) {
		t.Fatal("accepted candidate beyond queue cap")
	}
}

func TestDiscoveryAttemptLimits(t *testing.T) {
	q := NewDiscoveryDialQueue()
	base := time.Unix(1_800_000_000, 0)
	for i := 0; i < 5; i++ {
		wait, ok := q.attemptPermission("candidate", base.Add(time.Duration(i)*time.Minute))
		if !ok || wait != 0 {
			t.Fatalf("attempt %d denied: %v %v", i+1, wait, ok)
		}
	}
	if wait, ok := q.attemptPermission("candidate", base.Add(5*time.Minute)); ok || wait >= 0 {
		t.Fatalf("allowed sixth hourly attempt: %v %v", wait, ok)
	}
	if wait, ok := q.attemptPermission("candidate", base.Add(time.Hour+time.Second)); !ok || wait != 0 {
		t.Fatalf("did not reset hourly candidate limit: %v %v", wait, ok)
	}
	q = NewDiscoveryDialQueue()
	for i := 0; i < 10; i++ {
		if wait, ok := q.attemptPermission(fmt.Sprintf("peer-%d", i), base); !ok || wait != 0 {
			t.Fatalf("global attempt %d denied", i+1)
		}
	}
	if wait, ok := q.attemptPermission("peer-11", base); ok || wait <= 0 {
		t.Fatalf("global rate limit not applied: %v %v", wait, ok)
	}
}

func TestDiscoveryRunCancelsWorkers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		NewDiscoveryDialQueue().Run(ctx, func(context.Context, serverdescriptor.Descriptor) error { return nil })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("discovery workers did not stop")
	}
}
