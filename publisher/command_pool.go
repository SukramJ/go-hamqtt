// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"hash/fnv"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// commandPool runs command handlers on a fixed set of workers so the
// transport's read loop can hand off blocking work and return.
//
// The pool is this package's second dispatcher and deliberately not the
// first. [dispatcher], which carries the birth resync, collapses a burst
// onto one pending job — correct there, because every job it carries is the
// same idempotent replay. A command is the opposite: each one is distinct,
// none may be folded into another, and two for the same entity must keep
// their order. A queue refuses a job past its bound or once it is closed.
//
// Same-key jobs land on the same worker, chosen by an FNV-1a hash of the
// key, so per-key submission order is preserved while different workers run
// concurrently. The router keys on the inbound topic: two commands on one
// topic never reorder, and two topics wait for each other only where they
// share a worker.
type commandPool struct {
	log       *slog.Logger
	queues    []*commandQueue
	softDepth int
	wg        sync.WaitGroup
	// panics counts handler panics the workers contained, slow the handlers
	// that ran past slowHandler.
	panics, slow noise
}

// commandQueue is one worker's FIFO backlog: a mutex plus a condition
// variable over a slice, deliberately not a buffered channel.
//
// A buffered channel parks its sender once full, and the sender here is the
// transport's read loop — the same goroutine that delivers the
// acknowledgement a parked worker is waiting for. Waiting for room would
// therefore wait for a worker that can only make room once the waiter
// returns: the in-flight publish runs into its ack timeout, PINGRESP goes
// unread, and the keep-alive watchdog drops a link that was never actually
// broken. So a full queue never parks the sender: it refuses the new job,
// counts it and says so once per overflow, see [CommandConfig.MaxQueued].
type commandQueue struct {
	mu    sync.Mutex
	ready *sync.Cond
	jobs  []queuedJob
	bytes int
	// maxJobs and maxBytes bound jobs and bytes; zero or less is no bound.
	maxJobs, maxBytes int
	softDepth         int
	closed            bool
	// held keeps the worker from taking a job while a Start is still
	// subscribing, see [commandPool.hold].
	held bool
	// backlogged is set when the depth crossed softDepth upward and
	// cleared once it is back at half of it, so the backlog is logged once
	// per episode rather than once per job.
	backlogged bool
	// overflowing is set by the first refused job of an overflow and
	// cleared by the first job accepted at or below half the bounds, so a
	// queue that hovers at its bound under a steady flood reports one
	// overflow rather than one per handled command; overflowDropped counts
	// the run.
	overflowing     bool
	overflowDropped uint64
	// running is the key of the job the worker is on, "" while it is idle.
	running string
	// dropped counts the refused and discarded jobs of the router, across restarts.
	dropped *atomic.Uint64
}

type queuedJob struct {
	// key is the topic of the command, for the diagnostics of a slow one.
	key  string
	run  func()
	size int
	// barrier marks a [commandPool.flush] sentinel, which a discard keeps:
	// its waiter must be released whatever happens to the commands.
	barrier bool
}

// pushResult says what push did, for the caller to log outside its locks.
type pushResult struct {
	depth    int
	accepted bool
	closed   bool
	// backlog is set on the job that took the depth past the soft depth.
	backlog bool
	// overflow is set on the first job an overflow refused.
	overflow bool
	// overflowEnded carries the size of the overflow the accepted job
	// ended, zero when it ended none.
	overflowEnded uint64
}

func newCommandQueue(softDepth, maxJobs, maxBytes int, dropped *atomic.Uint64) *commandQueue {
	q := &commandQueue{softDepth: softDepth, maxJobs: maxJobs, maxBytes: maxBytes, dropped: dropped}
	q.ready = sync.NewCond(&q.mu)
	return q
}

// full reports whether a job of size has no room. An empty queue always
// has room, so a byte bound below one payload still lets commands through
// one at a time.
func (q *commandQueue) full(size int) bool {
	if len(q.jobs) == 0 {
		return false
	}
	if q.maxJobs > 0 && len(q.jobs) >= q.maxJobs {
		return true
	}
	return q.maxBytes > 0 && q.bytes+size > q.maxBytes
}

// belowHalf reports whether the queue is at or below half of each bound.
func (q *commandQueue) belowHalf() bool {
	return (q.maxJobs <= 0 || len(q.jobs) <= q.maxJobs/2) &&
		(q.maxBytes <= 0 || q.bytes <= q.maxBytes/2)
}

func (q *commandQueue) push(key string, job func(), size int) pushResult {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return pushResult{closed: true}
	}
	if q.full(size) {
		q.dropped.Add(1)
		q.overflowDropped++
		res := pushResult{depth: len(q.jobs), overflow: !q.overflowing}
		q.overflowing = true
		return res
	}
	res := pushResult{accepted: true}
	if q.overflowing && q.belowHalf() {
		res.overflowEnded = q.overflowDropped
		q.overflowing, q.overflowDropped = false, 0
	}
	q.jobs = append(q.jobs, queuedJob{key: key, run: job, size: size})
	q.bytes += size
	res.depth = len(q.jobs)
	if res.depth > q.softDepth && !q.backlogged {
		q.backlogged, res.backlog = true, true
	}
	q.ready.Signal()
	return res
}

// pop blocks until a job is available. ok is false once the queue is both
// closed and drained, which ends the worker. cleared is set on the job that
// brought a logged backlog back to half the soft depth.
func (q *commandQueue) pop() (job queuedJob, cleared, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.running = ""
	for (len(q.jobs) == 0 || q.held) && !q.closed {
		q.ready.Wait()
	}
	if len(q.jobs) == 0 {
		return queuedJob{}, false, false
	}
	j := q.jobs[0]
	q.jobs[0] = queuedJob{} // let the closure go while the slice header lives on
	q.jobs = q.jobs[1:]
	q.bytes -= j.size
	if q.backlogged && len(q.jobs) <= q.softDepth/2 {
		q.backlogged, cleared = false, true
	}
	q.running = j.key
	return j, cleared, true
}

func (q *commandQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.ready.Broadcast()
}

// hold stops the workers from taking jobs until [commandPool.release]; jobs
// are still accepted and queued. The router holds the pool for the length of
// Start: the pool has to exist before the first SUBSCRIBE, because a broker
// may deliver the moment it acknowledges one, but a command must not run
// before Start has succeeded — a Start that fails later would otherwise run
// it in a consumer that is told its start failed and has not finished
// wiring itself. Called before the pool is reachable by any delivery.
func (p *commandPool) hold() {
	for _, q := range p.queues {
		q.mu.Lock()
		q.held = true
		q.mu.Unlock()
	}
}

// release lets the workers take the jobs [commandPool.hold] kept back, in
// the order they were accepted.
func (p *commandPool) release() {
	for _, q := range p.queues {
		q.mu.Lock()
		q.held = false
		q.mu.Unlock()
		q.ready.Broadcast()
	}
}

// discard closes the pool without running the commands still queued, counts
// them into the router's dropped total and returns their number; it blocks
// until every worker has exited, as [commandPool.close] does. A flush
// barrier is not a command and still runs, so a [CommandRouter.WaitIdle]
// waiting on it returns.
func (p *commandPool) discard() int {
	if p == nil {
		return 0
	}
	n := p.drop()
	p.wg.Wait()
	return n
}

// drop is [commandPool.discard] without the wait for the workers.
func (p *commandPool) drop() int {
	n := 0
	for _, q := range p.queues {
		q.mu.Lock()
		kept := q.jobs[:0]
		for _, j := range q.jobs {
			if j.barrier {
				kept = append(kept, j)
			}
		}
		dropped := len(q.jobs) - len(kept)
		clear(q.jobs[len(kept):])
		q.jobs = kept
		q.bytes = 0
		q.closed = true
		q.dropped.Add(uint64(dropped)) //nolint:gosec // a length, never negative
		n += dropped
		q.mu.Unlock()
		q.ready.Broadcast()
	}
	return n
}

// newCommandPool starts workers goroutines. Both counts are clamped to at
// least one, so a misconfigured caller gets a working if serial pool rather
// than a panic at the far end of its boot. maxJobs and maxBytes of zero or
// less are no bound.
func newCommandPool(workers, softDepth, maxJobs, maxBytes int, dropped *atomic.Uint64, log *slog.Logger) *commandPool {
	if workers < 1 {
		workers = 1
	}
	if softDepth < 1 {
		softDepth = 1
	}
	p := &commandPool{log: log, queues: make([]*commandQueue, workers), softDepth: softDepth}
	for i := range p.queues {
		p.queues[i] = newCommandQueue(softDepth, maxJobs, maxBytes, dropped)
		p.wg.Add(1)
		go p.work(p.queues[i])
	}
	return p
}

func (p *commandPool) work(q *commandQueue) {
	defer p.wg.Done()
	for {
		job, cleared, ok := q.pop()
		if !ok {
			return
		}
		if cleared {
			p.log.Info("publisher.command.backlog_cleared", slog.Int("soft_depth", p.softDepth))
		}
		p.runJob(job)
	}
}

// slowHandler is how long a handler may run before the pool says so. A
// handler that never returns holds every later command of its worker, and
// without this line nothing would name it before the backlog does.
const slowHandler = time.Minute

func (p *commandPool) runJob(j queuedJob) {
	if !j.barrier {
		slow := time.AfterFunc(slowHandler, func() {
			if n, ok := p.slow.tick(); ok {
				p.log.Warn("publisher.command.handler_slow",
					peerAttr("topic", j.key), slog.Duration("running", slowHandler), slog.Uint64("count", n))
			}
		})
		defer slow.Stop()
	}
	// A handler panic must not take the worker, and with it every later
	// command on its topics, down with it.
	runContained(p.log, &p.panics, "publisher.command.handler_panic", j.run)
}

// enqueue hands job to the worker key hashes to and returns immediately,
// never blocking. size is what the job holds in memory, counted against
// the byte bound. It logs nothing: the caller holds the router's lock and
// logs the result after releasing it, because a logger is consumer code.
func (p *commandPool) enqueue(key string, size int, job func()) pushResult {
	return p.queues[poolIndex(key, len(p.queues))].push(key, job, size)
}

// close stops accepting jobs and blocks until every worker has drained its
// queue and exited. Idempotent, and a no-op on a nil pool — a router that
// never started has none.
func (p *commandPool) close() {
	if p == nil {
		return
	}
	for _, q := range p.queues {
		q.close()
	}
	p.wg.Wait()
}

// stopGrace is how long [commandPool.closeWithin] waits for the running jobs
// to return once their context is cancelled.
const stopGrace = time.Second

// closeWithin is [commandPool.close] on a budget: it stops accepting jobs
// and lets the workers drain for at most budget, then discards what has not
// started and calls cancel, which ends the context of the jobs running at
// that moment. It waits [stopGrace] for them, and returns how many commands
// it discarded and the keys of the jobs that run on regardless. A negative
// budget is close.
func (p *commandPool) closeWithin(budget time.Duration, cancel func()) (discarded int, running []string) {
	if p == nil {
		return 0, nil
	}
	if budget < 0 {
		p.close()
		return 0, nil
	}
	for _, q := range p.queues {
		q.close()
	}
	drained := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(drained)
	}()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case <-drained:
		return 0, nil
	case <-timer.C:
	}
	discarded = p.drop()
	cancel()
	timer.Reset(stopGrace)
	select {
	case <-drained:
		return discarded, nil
	case <-timer.C:
	}
	for _, q := range p.queues {
		q.mu.Lock()
		if q.running != "" {
			running = append(running, q.running)
		}
		q.mu.Unlock()
	}
	return discarded, running
}

// flush blocks until every job enqueued before this call has run, by driving
// a sentinel through each queue. A no-op once close has run, and on a nil
// pool.
func (p *commandPool) flush() {
	if p == nil {
		return
	}
	dones := make([]chan struct{}, 0, len(p.queues))
	for _, q := range p.queues {
		done := make(chan struct{})
		if res := q.pushSentinel(func() { close(done) }); !res.accepted {
			continue
		}
		dones = append(dones, done)
	}
	for _, done := range dones {
		<-done
	}
}

// pushSentinel queues a barrier job past every bound: [commandPool.flush]
// must reach each worker even while its queue is full.
func (q *commandQueue) pushSentinel(job func()) pushResult {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return pushResult{closed: true}
	}
	q.jobs = append(q.jobs, queuedJob{run: job, barrier: true})
	q.ready.Signal()
	return pushResult{accepted: true, depth: len(q.jobs)}
}

// poolIndex hashes key to a worker slot in [0, n).
func poolIndex(key string, n int) int {
	if n <= 1 {
		return 0
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return int(h.Sum32() % uint32(n)) //nolint:gosec // n is a small worker count
}
