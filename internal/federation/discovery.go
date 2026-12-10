package federation

import (
	"context"
	"sync"
	"time"

	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
)

const DiscoveryQueueCapacity = 256

// DiscoveryDialQueue enforces the federation v1 queue, concurrency and attempt limits.
type DiscoveryDialQueue struct {
	mu             sync.Mutex
	queue          chan serverdescriptor.Descriptor
	queued         map[string]bool
	inflight       map[string]bool
	lastAttempt    map[string]time.Time
	attempts       map[string][]time.Time
	globalAttempts []time.Time
	dials          chan struct{}
}

// NewDiscoveryDialQueue creates a bounded queue with at most two concurrent dials.
func NewDiscoveryDialQueue() *DiscoveryDialQueue {
	return &DiscoveryDialQueue{queue: make(chan serverdescriptor.Descriptor, DiscoveryQueueCapacity), queued: map[string]bool{}, inflight: map[string]bool{}, lastAttempt: map[string]time.Time{}, attempts: map[string][]time.Time{}, dials: make(chan struct{}, 2)}
}

// Enqueue adds a verified descriptor once. A full queue discards the newest candidate.
func (q *DiscoveryDialQueue) Enqueue(d serverdescriptor.Descriptor) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if d.ServerID == "" || q.queued[d.ServerID] || q.inflight[d.ServerID] {
		return false
	}
	select {
	case q.queue <- d:
		q.queued[d.ServerID] = true
		return true
	default:
		return false
	}
}

// Run consumes candidates until ctx is canceled. The dial callback must enforce identity policy and verify the handshake ID.
func (q *DiscoveryDialQueue) Run(ctx context.Context, dial func(context.Context, serverdescriptor.Descriptor) error) {
	for worker := 0; worker < 2; worker++ {
		go q.worker(ctx, dial)
	}
	<-ctx.Done()
}

func (q *DiscoveryDialQueue) worker(ctx context.Context, dial func(context.Context, serverdescriptor.Descriptor) error) {
	for {
		select {
		case <-ctx.Done():
			return
		case d := <-q.queue:
			q.mu.Lock()
			delete(q.queued, d.ServerID)
			q.inflight[d.ServerID] = true
			q.mu.Unlock()
			q.dials <- struct{}{}
			q.runCandidate(ctx, d, dial)
			<-q.dials
			q.mu.Lock()
			delete(q.inflight, d.ServerID)
			q.mu.Unlock()
		}
	}
}

func (q *DiscoveryDialQueue) runCandidate(ctx context.Context, d serverdescriptor.Descriptor, dial func(context.Context, serverdescriptor.Descriptor) error) {
	for ctx.Err() == nil {
		wait, allowed := q.attemptPermission(d.ServerID, time.Now())
		if !allowed {
			if wait < 0 {
				return
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
				continue
			}
		}
		if d.ExpiresAt <= uint64(time.Now().Unix()) {
			return
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := dial(attemptCtx, d)
		cancel()
		if err != nil {
			go q.retryAfter(ctx, d, time.Minute)
		}
		return
	}
}

func (q *DiscoveryDialQueue) retryAfter(ctx context.Context, d serverdescriptor.Descriptor, delay time.Duration) {
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return
	case <-t.C:
		q.Enqueue(d)
	}
}

// attemptPermission returns a wait duration, false if the candidate reached five attempts in one hour, or true to dial now.
func (q *DiscoveryDialQueue) attemptPermission(serverID string, now time.Time) (time.Duration, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	minute := now.Add(-time.Minute)
	hour := now.Add(-time.Hour)
	global := q.globalAttempts[:0]
	for _, at := range q.globalAttempts {
		if at.After(minute) {
			global = append(global, at)
		}
	}
	q.globalAttempts = global
	attempts := q.attempts[serverID][:0]
	for _, at := range q.attempts[serverID] {
		if at.After(hour) {
			attempts = append(attempts, at)
		}
	}
	q.attempts[serverID] = attempts
	if len(attempts) >= 5 {
		return -1, false
	}
	wait := time.Duration(0)
	if last := q.lastAttempt[serverID]; !last.IsZero() && now.Before(last.Add(time.Minute)) {
		wait = last.Add(time.Minute).Sub(now)
	}
	if len(global) >= 10 {
		globalWait := global[0].Add(time.Minute).Sub(now)
		if globalWait > wait {
			wait = globalWait
		}
	}
	if wait > 0 {
		return wait, false
	}
	q.lastAttempt[serverID] = now
	q.attempts[serverID] = append(attempts, now)
	q.globalAttempts = append(global, now)
	return 0, true
}
