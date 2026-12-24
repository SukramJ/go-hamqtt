// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func heapInUse() uint64 {
	runtime.GC()
	var s runtime.MemStats
	runtime.ReadMemStats(&s)
	return s.HeapAlloc
}

// The supersede snapshot this connection remembers costs the same per
// retained config whatever its topic's length: it answers "was this topic
// retained?", and it need not keep the topics to answer that. Not parallel:
// it measures the heap.
func TestTheSupersedeSnapshotMemoDoesNotKeepTheTopics(t *testing.T) {
	f := newFake()
	const planted, objLen = 2000, 30000
	long := strings.Repeat("o", objLen)
	for k := range planted {
		f.seed("homeassistant/sensor/p"+strconv.Itoa(k)+long+"/config", []byte("{}"))
	}
	r := New(f, Config{SupersedeObserved: true, SweepWindow: 50 * time.Millisecond, Logger: discardLogger()})
	if _, err := r.retainedConfigs(context.Background(), []string{"homeassistant/sensor/mine/x/config"}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.retained = map[string][]byte{}
	f.mu.Unlock()
	before := heapInUse()
	r.mu.Lock()
	n := len(r.observed)
	r.observed = nil
	r.mu.Unlock()
	freed := int64(before) - int64(heapInUse())
	if n != planted {
		t.Fatalf("fixture: the memo holds %d configs, want %d", n, planted)
	}
	if freed > 2<<20 {
		t.Fatalf("the memo of %d configs held %d MiB: it keeps the topics", n, freed>>20)
	}
}

// Past maxObservedConfigs the memo is not kept at all: the connection
// retracts blindly, which is always correct and only costs messages.
func TestTheSupersedeSnapshotMemoIsBoundedInCount(t *testing.T) {
	t.Parallel()
	f := newFake()
	for k := range maxObservedConfigs + 1 {
		f.seed("homeassistant/sensor/p"+strconv.Itoa(k)+"/config", []byte("{}"))
	}
	r := New(f, Config{SupersedeObserved: true, SweepWindow: 50 * time.Millisecond, Logger: discardLogger()})
	absent := "homeassistant/sensor/mine/x/config"
	held, err := r.retainedConfigs(context.Background(), []string{absent})
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	n, taken := len(r.observed), r.observedTaken
	r.mu.Unlock()
	if held != nil || n != 0 || !taken {
		t.Fatalf("memo of %d configs (taken %v, answer %v): want none kept and the blind round", n, taken, held != nil)
	}
	if err := r.supersede(context.Background(), []string{absent}); err != nil {
		t.Fatal(err)
	}
	if got := f.retractions(); len(got) != 1 || got[0] != absent {
		t.Fatalf("retracted %v, want the blind round's [%s]", got, absent)
	}
}
