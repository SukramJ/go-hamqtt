// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testInstance(t *testing.T, tr Transport, cfg InstanceConfig) *Instance {
	t.Helper()
	if cfg.Layout == nil {
		cfg.Layout = smartHomeLayout(t, "zendure")
	}
	if cfg.Name == "" {
		cfg.Name = "go-zendure2mqtt"
	}
	if cfg.Version == "" {
		cfg.Version = "1.2.3"
	}
	if cfg.Started.IsZero() {
		cfg.Started = time.Date(2026, 10, 6, 8, 0, 0, 0, time.FixedZone("CEST", 2*3600))
	}
	if cfg.Logger == nil {
		cfg.Logger = discardLogger()
	}
	i := NewInstance(tr, cfg)
	i.env.host = func() (string, error) { return "pi4", nil }
	i.env.pid = 4242
	i.env.goVersion = "go1.27.1"
	return i
}

// TestInfoGolden pins `<name>/info` to the byte: the mqtt-smarthome 2.0 §6 fields, `go` as
// the runtime key, `started` in UTC ISO 8601 with milliseconds, and the
// project's own fields beside them.
func TestInfoGolden(t *testing.T) {
	t.Parallel()

	f := newFake()
	i := testInstance(t, f, InstanceConfig{Extra: map[string]any{"site": "roof"}})
	if err := i.AnnounceInfo(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := lastPublish(t, f)
	want := `{"go":"go1.27.1","host":"pi4","maintenance":true,"name":"go-zendure2mqtt",` +
		`"pid":4242,"site":"roof","spec":"2.0","started":"2026-10-06T06:00:00.000Z","version":"1.2.3"}`
	if got.topic != "zendure/info" || string(got.payload) != want {
		t.Errorf("%s = %s\nwant %s", got.topic, got.payload, want)
	}
	if !got.retain || got.qos != 0 {
		t.Errorf("retain/qos = %v/%d", got.retain, got.qos)
	}
}

// TestInfoFulfilsTheSpec reads `info` as a consumer of spec §6 does: found
// under `+/info`, every required and recommended field present with its type,
// `maintenance` following the configuration.
func TestInfoFulfilsTheSpec(t *testing.T) {
	t.Parallel()

	started := time.Date(2026, 3, 1, 23, 30, 15, 250e6, time.FixedZone("", -5*3600))
	for _, disabled := range []bool{false, true} {
		f := newFake()
		i := testInstance(t, f, InstanceConfig{Started: started, MaintenanceDisabled: disabled})
		if err := i.AnnounceInfo(context.Background()); err != nil {
			t.Fatal(err)
		}
		got := lastPublish(t, f)
		if name, rest, _ := strings.Cut(got.topic, "/"); name == "" || rest != "info" || !got.retain {
			t.Errorf("published %s retain %v, want <name>/info retained", got.topic, got.retain)
		}
		// Pointers tell an absent field from a zero one; the types reject a
		// number sent as text and a pid with a fraction.
		var doc struct {
			Name, Version, Spec, Go, Host *string
			PID                           *int
			Started                       *time.Time
			Maintenance                   *bool
		}
		if err := json.Unmarshal(got.payload, &doc); err != nil {
			t.Fatalf("%v: %s", err, got.payload)
		}
		for field, v := range map[string]*string{
			"name": doc.Name, "version": doc.Version, "spec": doc.Spec, "go": doc.Go, "host": doc.Host,
		} {
			if v == nil || *v == "" {
				t.Errorf("%s missing or empty: %s", field, got.payload)
			}
		}
		if doc.Spec != nil && *doc.Spec != "2.0" {
			t.Errorf("spec = %q", *doc.Spec)
		}
		if doc.PID == nil || *doc.PID <= 0 {
			t.Errorf("pid missing or not positive: %s", got.payload)
		}
		if doc.Started == nil || !doc.Started.Equal(started) {
			t.Errorf("started = %v, want the instant %v", doc.Started, started)
		}
		if doc.Maintenance == nil || *doc.Maintenance == disabled {
			t.Errorf("maintenance disabled = %v, but info says %s", disabled, got.payload)
		}
	}
}

// TestInfoReservedKeysCannotBeOverridden: spec §6 forbids redefining them.
func TestInfoReservedKeysCannotBeOverridden(t *testing.T) {
	t.Parallel()

	i := testInstance(t, newFake(), InstanceConfig{
		Extra:               map[string]any{"name": "other2mqtt", "maintenance": true, "commit": "abc"},
		MaintenanceDisabled: true,
	})
	body, _ := i.Info()
	var info map[string]any
	_ = json.Unmarshal(body, &info)
	if info["name"] != "go-zendure2mqtt" || info["maintenance"] != false || info["commit"] != "abc" {
		t.Errorf("info = %s", body)
	}
}

// TestInfoExtraFuncIsResolvedPerRender: a field that changes at runtime —
// loom's list of connected centrals — is read when `info` is rendered, wins
// over the static Extra, and still cannot redefine a spec §6 key.
func TestInfoExtraFuncIsResolvedPerRender(t *testing.T) {
	t.Parallel()

	centrals := make([]string, 0, 2)
	centrals = append(centrals, "ccu1")
	i := testInstance(t, newFake(), InstanceConfig{
		Extra: map[string]any{"centrals": "static", "commit": "abc"},
		ExtraFunc: func() map[string]any {
			return map[string]any{"centrals": centrals, "pid": 1}
		},
	})
	read := func() map[string]any {
		body, err := i.Info()
		if err != nil {
			t.Fatal(err)
		}
		var info map[string]any
		if err := json.Unmarshal(body, &info); err != nil {
			t.Fatal(err)
		}
		return info
	}
	info := read()
	if got, _ := json.Marshal(info["centrals"]); string(got) != `["ccu1"]` || info["commit"] != "abc" {
		t.Errorf("info = %v", info)
	}
	if info["pid"] != float64(4242) {
		t.Errorf("ExtraFunc redefined pid: %v", info["pid"])
	}
	centrals = append(centrals, "ccu2")
	if got, _ := json.Marshal(read()["centrals"]); string(got) != `["ccu1","ccu2"]` {
		t.Errorf("centrals not re-resolved: %s", got)
	}
}

// maintenanceRig is an instance wired to a command router over a broker that
// echoes, so a test publishes a maintenance command as a consumer does.
type maintenanceRig struct {
	broker *cmdBroker
	router *CommandRouter
	log    *syncLog
}

func newMaintenanceRig(t *testing.T, cfg InstanceConfig, router CommandConfig) maintenanceRig {
	t.Helper()
	rig := maintenanceRig{broker: newCmdBroker(), log: &syncLog{}}
	cfg.Logger = rig.log.logger()
	router.Logger = rig.log.logger()
	rig.router = NewCommandRouter(rig.broker, router)
	i := testInstance(t, newFake(), cfg)
	if err := i.Register(rig.router); err != nil {
		t.Fatal(err)
	}
	if err := rig.router.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rig.router.Stop(context.Background()) })
	return rig
}

func (m maintenanceRig) send(topic, payload string, retained bool) {
	m.broker.fanout(topic, []byte(payload), retained)
	m.router.WaitIdle()
}

// TestMaintenanceLogLevel: spec §7's four levels onto slog, any case, the
// `{"val": …}` form too; anything else is a rejected request logged at warn.
func TestMaintenanceLogLevel(t *testing.T) {
	t.Parallel()

	var level slog.LevelVar
	rig := newMaintenanceRig(t, InstanceConfig{SetLogLevel: LevelVarSetter(&level)}, CommandConfig{})
	cases := []struct {
		payload string
		want    slog.Level
	}{
		{"debug", slog.LevelDebug}, {"WARN", slog.LevelWarn}, {`{"val":"error"}`, slog.LevelError}, {"info", slog.LevelInfo},
	}
	for _, c := range cases {
		rig.send("zendure/maintenance/set/loglevel", c.payload, false)
		if level.Level() != c.want {
			t.Errorf("%q: level = %v, want %v", c.payload, level.Level(), c.want)
		}
	}
	rig.send("zendure/maintenance/set/loglevel", "verbose", false)
	if level.Level() != slog.LevelInfo || !strings.Contains(rig.log.String(), "msg=publisher.maintenance.loglevel_rejected") {
		t.Errorf("unknown level: %v\n%s", level.Level(), rig.log.String())
	}
}

// TestMaintenanceRestartRefusedWhenUnsupervised: a restart without a
// supervisor is a stop, so it is refused and said at warn; supervised, it
// runs the consumer's shutdown.
func TestMaintenanceRestartRefusedWhenUnsupervised(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	shutdown := func() { calls.Add(1) }

	rig := newMaintenanceRig(t, InstanceConfig{Shutdown: shutdown, Supervised: func() bool { return false }}, CommandConfig{})
	rig.send("zendure/maintenance/set/restart", "1", false)
	if !strings.Contains(rig.log.String(), "level=WARN msg=publisher.maintenance.restart_refused") {
		t.Errorf("refusal not logged at warn:\n%s", rig.log.String())
	}

	unanswered := newMaintenanceRig(t, InstanceConfig{Shutdown: shutdown}, CommandConfig{})
	unanswered.send("zendure/maintenance/set/restart", "1", false)
	if calls.Load() != 0 {
		t.Fatalf("shutdown ran %d times without a supervisor", calls.Load())
	}

	done := make(chan struct{})
	supervised := newMaintenanceRig(t, InstanceConfig{
		Shutdown:   func() { calls.Add(1); close(done) },
		Supervised: func() bool { return true },
	}, CommandConfig{})
	supervised.send("zendure/maintenance/set/restart", "now", false)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("supervised restart did not run the shutdown")
	}
	if calls.Load() != 1 {
		t.Errorf("shutdown ran %d times", calls.Load())
	}
}

// TestMaintenanceIgnoresRetainedAndUnknown: a retained command is ignored even
// on a router that delivers retained messages, and an unknown maintenance
// command is logged at warn (spec §7).
func TestMaintenanceIgnoresRetainedAndUnknown(t *testing.T) {
	t.Parallel()

	var level slog.LevelVar
	rig := newMaintenanceRig(t, InstanceConfig{SetLogLevel: LevelVarSetter(&level)}, CommandConfig{DeliverRetained: true})
	rig.send("zendure/maintenance/set/loglevel", "debug", true)
	if level.Level() != slog.LevelInfo {
		t.Error("a retained loglevel command was applied")
	}
	rig.send("zendure/maintenance/set/wipe", "1", false)
	if !strings.Contains(rig.log.String(), "level=WARN msg=publisher.maintenance.unknown topic=zendure/maintenance/set/wipe") {
		t.Errorf("unknown command not logged at warn:\n%s", rig.log.String())
	}
}

// TestMaintenanceEmptyPayload: on a router that normalises every `set`, an
// empty payload still is a restart, whose payload spec §7 leaves open, but no
// log level. A retained restart is ignored even where the router delivers it.
func TestMaintenanceEmptyPayload(t *testing.T) {
	t.Parallel()

	const restart, loglevel = "zendure/maintenance/set/restart", "zendure/maintenance/set/loglevel"
	var asked atomic.Int32
	var level slog.LevelVar
	level.Set(slog.LevelError)
	down := make(chan struct{})
	rig := newMaintenanceRig(t, InstanceConfig{
		SetLogLevel: LevelVarSetter(&level),
		Supervised:  func() bool { asked.Add(1); return true },
		Shutdown:    func() { close(down) },
	}, CommandConfig{NormalizeSet: true, DeliverRetained: true})

	rig.send(loglevel, "", false)
	if level.Level() != slog.LevelError || strings.Contains(rig.log.String(), "level=WARN") {
		t.Errorf("empty loglevel: level %v\n%s", level.Level(), rig.log.String())
	}
	rig.send(loglevel, "debug", false)
	if level.Level() != slog.LevelDebug {
		t.Errorf("level = %v, want debug", level.Level())
	}

	// Supervised is asked on the router's worker before any shutdown, so once
	// send returns, no question means no restart.
	rig.send(restart, "", true)
	if n := asked.Load(); n != 0 {
		t.Fatalf("a retained restart was acted on\n%s", rig.log.String())
	}
	rig.send(restart, "", false)
	select {
	case <-down:
	case <-time.After(5 * time.Second):
		t.Fatalf("an empty restart did not run the shutdown\n%s", rig.log.String())
	}
}

// TestMaintenanceDisabled: no route, no stats, and info says so.
func TestMaintenanceDisabled(t *testing.T) {
	t.Parallel()

	b := newCmdBroker()
	r := NewCommandRouter(b, CommandConfig{Logger: discardLogger()})
	i := testInstance(t, newFake(), InstanceConfig{MaintenanceDisabled: true})
	if err := i.Register(r); err != nil {
		t.Fatal(err)
	}
	if len(r.Filters()) != 0 {
		t.Errorf("routes = %v", r.Filters())
	}
	if err := i.RunStats(context.Background()); !errors.Is(err, ErrStatsOff) {
		t.Errorf("RunStats = %v", err)
	}
	if i.Maintenance() {
		t.Error("Maintenance() = true")
	}
}

// TestStatsInterval: the operator's 0 is off, never the default.
func TestStatsInterval(t *testing.T) {
	t.Parallel()

	if StatsInterval(0) != StatsOff || StatsInterval(-5) != StatsOff || StatsInterval(30) != 30*time.Second {
		t.Error("StatsInterval mapping")
	}
	if i := testInstance(t, newFake(), InstanceConfig{}); i.interval != DefaultStatsInterval {
		t.Errorf("default interval = %v", i.interval)
	}
	off := testInstance(t, newFake(), InstanceConfig{StatsInterval: StatsInterval(0)})
	if err := off.RunStats(context.Background()); !errors.Is(err, ErrStatsOff) {
		t.Errorf("RunStats = %v", err)
	}
}

// checkStatsShape says what a `<name>/maintenance/stats` document lacks of
// the spec §7 fields this module promises everywhere: each a non-negative
// number, `rss` above zero. `cpu` may be absent, but not another type.
func checkStatsShape(payload []byte) error {
	var doc map[string]any
	if err := json.Unmarshal(payload, &doc); err != nil {
		return fmt.Errorf("stats are not a JSON object: %w", err)
	}
	for _, field := range []string{"rss", "heapUsed", "heapTotal", "uptime", "ts"} {
		if n, ok := doc[field].(float64); !ok || n < 0 {
			return fmt.Errorf("stats field %s = %v, want a number", field, doc[field])
		}
	}
	if doc["rss"] == float64(0) {
		return errors.New("stats field rss is zero")
	}
	if cpu, present := doc["cpu"]; present {
		if _, ok := cpu.(float64); !ok {
			return fmt.Errorf("stats field cpu = %v, want a number", cpu)
		}
	}
	return nil
}

// TestStatsPublishedWithoutStatm: a host without a statm file still gets a
// complete document on the wire.
func TestStatsPublishedWithoutStatm(t *testing.T) {
	t.Parallel()

	f := newFake()
	i := testInstance(t, f, InstanceConfig{})
	now := i.cfg.Started.Add(time.Minute)
	i.publishStats(context.Background(), newStatsSampler(i.cfg.Started, filepath.Join(t.TempDir(), "no-statm")), now)
	got := lastPublish(t, f)
	if got.topic != "zendure/maintenance/stats" || !got.retain {
		t.Errorf("published %s retain %v", got.topic, got.retain)
	}
	if err := checkStatsShape(got.payload); err != nil {
		t.Errorf("%v: %s", err, got.payload)
	}
}

// TestResidentApprox: mapped less released, and never below zero, which an
// unsigned difference would turn into a huge reading.
func TestResidentApprox(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ total, released, want uint64 }{
		{4096, 0, 4096}, {4096, 1024, 3072}, {4096, 4096, 0}, {1024, 4096, 0},
	} {
		if got := residentApprox(c.total, c.released); got != c.want {
			t.Errorf("residentApprox(%d, %d) = %d, want %d", c.total, c.released, got, c.want)
		}
	}
}

// TestStatsWithoutProc: off Linux there is no statm, and rss is the Go
// runtime's approximation rather than missing.
func TestStatsWithoutProc(t *testing.T) {
	t.Parallel()

	s := newStatsSampler(time.Now().Add(-90*time.Second), filepath.Join(t.TempDir(), "absent"))
	body, err := json.Marshal(s.sample(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(body, &got)
	if rss, ok := got["rss"].(float64); !ok || rss <= 0 {
		t.Errorf("rss missing or zero without /proc: %s", body)
	}
	for _, k := range []string{"heapUsed", "heapTotal", "uptime", "ts"} {
		if _, ok := got[k].(float64); !ok {
			t.Errorf("%s missing: %s", k, body)
		}
	}
	if got["uptime"] != float64(90) {
		t.Errorf("uptime = %v", got["uptime"])
	}
	if got["heapTotal"].(float64) < got["heapUsed"].(float64) {
		t.Errorf("heapTotal < heapUsed: %s", body)
	}
}

// TestStatsReadsStatm: the second statm field is resident pages.
func TestStatsReadsStatm(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "statm")
	if err := os.WriteFile(path, []byte("1000 250 100 1 0 300 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rss, ok := residentBytes(path)
	if !ok || rss != uint64(250*os.Getpagesize()) {
		t.Errorf("rss = %d, %v", rss, ok)
	}
	if err := os.WriteFile(path, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := residentBytes(path); ok {
		t.Error("garbage parsed")
	}
}

// TestRunStatsPublishes: the first document goes out at start, retained on
// `<name>/maintenance/stats`, and on every platform it has the shape
// [checkStatsShape] asks for.
func TestRunStatsPublishes(t *testing.T) {
	t.Parallel()

	f := newFake()
	i := testInstance(t, f, InstanceConfig{StatsInterval: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- i.RunStats(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for !f.holds("zendure/maintenance/stats") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("RunStats = %v", err)
	}
	got := lastPublish(t, f)
	if got.topic != "zendure/maintenance/stats" || !got.retain {
		t.Fatalf("published %s retain %v", got.topic, got.retain)
	}
	var stats map[string]any
	if err := json.Unmarshal(got.payload, &stats); err != nil {
		t.Fatal(err)
	}
	if err := checkStatsShape(got.payload); err != nil {
		t.Errorf("%v: %s", err, got.payload)
	}
	if _, ok := stats["eventLoopLag"]; ok {
		t.Error("eventLoopLag published")
	}
}

// TestMaintenanceProjectCommands: a project command runs its handler with the
// payload normalised like a `set`, an empty or retained one never arrives,
// and a key that would shadow `loglevel` or `restart`, or would not be one
// topic level, is dropped at construction with a warning.
func TestMaintenanceProjectCommands(t *testing.T) {
	t.Parallel()

	var got []string
	var level slog.LevelVar
	rig := newMaintenanceRig(t, InstanceConfig{
		SetLogLevel: LevelVarSetter(&level),
		Commands: map[string]MaintenanceHandler{
			"report":   func(_ context.Context, v SetValue) { got = append(got, v.Text) },
			"loglevel": func(context.Context, SetValue) { t.Error("loglevel shadowed") },
			"a/b":      func(context.Context, SetValue) { t.Error("multi-level key routed") },
			"":         func(context.Context, SetValue) { t.Error("empty key routed") },
			"nil":      nil,
		},
	}, CommandConfig{DeliverRetained: true})

	rig.send("zendure/maintenance/set/report", "SN123", false)
	rig.send("zendure/maintenance/set/report", `{"val":"SN456"}`, false)
	rig.send("zendure/maintenance/set/report", "", false)
	rig.send("zendure/maintenance/set/report", "SN789", true)
	rig.send("zendure/maintenance/set/loglevel", "debug", false)
	rig.send("zendure/maintenance/set/a/b", "1", false)
	rig.send("zendure/maintenance/set/nil", "1", false)

	if strings.Join(got, ",") != "SN123,SN456" {
		t.Errorf("report handler got %q", got)
	}
	if level.Level() != slog.LevelDebug {
		t.Errorf("loglevel = %v", level.Level())
	}
	logs := rig.log.String()
	for _, key := range []string{"key=loglevel", "key=a/b", `key=""`, "key=nil"} {
		if !strings.Contains(logs, "msg=publisher.instance.invalid_command "+key) {
			t.Errorf("%s not dropped with a warning:\n%s", key, logs)
		}
	}
	if !strings.Contains(logs, "msg=publisher.maintenance.unknown topic=zendure/maintenance/set/a/b") {
		t.Errorf("a/b not unknown:\n%s", logs)
	}
}

// TestPublishMaintenance: a project document lands retained under
// `maintenance/`, the instance's own items are refused, and nothing is
// published when maintenance is off.
func TestPublishMaintenance(t *testing.T) {
	t.Parallel()

	f := newFake()
	i := testInstance(t, f, InstanceConfig{})
	if err := i.PublishMaintenance(context.Background(), []byte(`{"code":"ok"}`), "report"); err != nil {
		t.Fatal(err)
	}
	got := lastPublish(t, f)
	if got.topic != "zendure/maintenance/report" || !got.retain || string(got.payload) != `{"code":"ok"}` {
		t.Errorf("published %s retain %v %s", got.topic, got.retain, got.payload)
	}
	for _, item := range [][]string{nil, {"set", "x"}, {"stats"}, {"a/b"}, {"report", ""}, {"a+b"}} {
		if err := i.PublishMaintenance(context.Background(), nil, item...); err == nil {
			t.Errorf("item %q accepted", item)
		}
	}

	off := testInstance(t, newFake(), InstanceConfig{MaintenanceDisabled: true})
	if err := off.PublishMaintenance(context.Background(), nil, "report"); !errors.Is(err, ErrMaintenanceDisabled) {
		t.Errorf("disabled: %v", err)
	}
}
