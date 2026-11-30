// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// TestSweepRetractFailuresAreLimited pins that a sweep whose retractions all
// fail writes a bounded number of warnings. The topics come from the
// broker's retained tree and the failures from its answers, so without the
// limiter one pass writes one line per retained config (HQ-P3-test-04).
func TestSweepRetractFailuresAreLimited(t *testing.T) {
	t.Parallel()
	f := newFake()
	for i := range floodN {
		f.seed(fmt.Sprintf("homeassistant/sensor/ccu_old%d/x/config", i), []byte(`{"old":1}`))
	}
	f.failPublish = func(topic string) error {
		if strings.HasPrefix(topic, "homeassistant/sensor/ccu_old") {
			return errors.New("refused")
		}
		return nil
	}
	log := &syncLog{}
	r := New(f, Config{Logger: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	res, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(res.Retracted) != 0 {
		t.Fatalf("retracted %d topics, want none", len(res.Retracted))
	}
	if got := countMsg(log.String(), "publisher.sweep.retract_failed"); got < 1 || got > floodLimit {
		t.Fatalf("%d failed retractions wrote %d warnings, want 1..%d", floodN, got, floodLimit)
	}
}
