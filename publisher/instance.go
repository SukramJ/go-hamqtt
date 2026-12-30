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
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"sukramj.dev/go-hamqtt/topic"
)

// SpecVersion is the mqtt-smarthome specification version this module
// implements, as `<name>/info` announces it (spec §2 and §6).
const SpecVersion = "2.0"

// DefaultStatsInterval is how often `<name>/maintenance/stats` is published
// when [InstanceConfig.StatsInterval] is zero (spec §9's default).
const DefaultStatsInterval = 60 * time.Second

// StatsOff switches the stats topic off when set as
// [InstanceConfig.StatsInterval].
// It is negative because zero is the field's unset value and means the
// default; [StatsInterval] maps an operator's `0` onto it.
const StatsOff time.Duration = -1

// StatsInterval turns an operator-supplied interval in seconds into the
// [InstanceConfig.StatsInterval] that means it: 0 is [StatsOff], as spec §7
// defines it, never "unset". `time.Duration(n) * time.Second` would turn the
// operator's 0 into the 60 s default.
func StatsInterval(seconds int) time.Duration {
	if seconds <= 0 {
		return StatsOff
	}
	return time.Duration(seconds) * time.Second
}

// DefaultRestartLatch is the [InstanceConfig.RestartLatch] a zero value
// means.
const DefaultRestartLatch = 30 * time.Second

// reservedInfoKeys are the `<name>/info` fields the instance itself answers;
// spec §6 forbids an adapter to redefine them.
var reservedInfoKeys = map[string]bool{
	"name": true, "version": true, "spec": true, "go": true,
	"host": true, "pid": true, "started": true, "maintenance": true,
}

// reservedCommands are the maintenance commands the instance answers itself.
var reservedCommands = map[string]bool{"loglevel": true, "restart": true}

// reservedItems are the maintenance items the instance publishes or routes
// itself; [Instance.PublishMaintenance] refuses them.
var reservedItems = map[string]bool{topic.FunctionSet: true, "stats": true}

// InstanceConfig parameterises an [Instance].
type InstanceConfig struct {
	// Layout names the instance's topics. Required.
	Layout topic.SmartHomeLayout

	// Name is the adapter's project name, `info.name` — the Go project, not
	// an npm package a tool would offer updates for. Required.
	Name string
	// Version is the adapter version, `info.version`. Required.
	Version string
	// Started is the process start, `info.started`. Zero means when this
	// package was initialised.
	Started time.Time
	// Extra are project fields added to `info`. A key the instance answers
	// itself is dropped with a warning at construction.
	Extra map[string]any
	// ExtraFunc supplies project fields resolved every time `info` is
	// rendered — [Instance.Info] and so [Instance.AnnounceInfo] — for a
	// value that changes at runtime, such as the set of upstream
	// controllers an instance is connected to. Its fields are applied after
	// Extra and win over it; a key the instance answers itself is dropped
	// with a warning, as for Extra. Nil is fine. It is called on whatever
	// goroutine renders `info` and must not block.
	ExtraFunc func() map[string]any

	// MaintenanceDisabled switches spec §7 off: no maintenance commands are
	// routed, no stats are published, and `info.maintenance` says false.
	// The zero value is enabled, as the spec recommends.
	//
	// Enabled maintenance is remote control: whoever may publish on
	// `<name>/maintenance/set/#` can change the log level and, under a
	// supervisor, restart the process. The broker's ACL must keep that
	// topic writable by the operator's tooling alone; see the README's
	// security section.
	MaintenanceDisabled bool
	// SetLogLevel applies `maintenance/set/loglevel`. Nil refuses the
	// command with a warning. [LevelVarSetter] adapts a [slog.LevelVar].
	SetLogLevel func(slog.Level)
	// Supervised answers whether a supervisor restarts the process after a
	// clean exit. Nil, or false, refuses `maintenance/set/restart`: without
	// a supervisor a restart is a stop.
	Supervised func() bool
	// Shutdown starts the graceful shutdown a restart is: the consumer's
	// own path, which publishes `connected` 0 and exits 0. It runs on a
	// goroutine of its own, because a shutdown that stops the command
	// router waits for the very handler that called it, and at most once
	// per instance: a second restart while the first is shutting down is
	// ignored.
	Shutdown func()
	// RestartLatch is how long after Started a `restart` is refused, so a
	// stream of restart commands restarts a supervised process at most
	// once per latch rather than once per supervisor delay. Zero means
	// [DefaultRestartLatch]; a negative value means no latch.
	RestartLatch time.Duration
	// StatsInterval is the period of `maintenance/stats`. Zero means
	// [DefaultStatsInterval]; [StatsOff] switches it off.
	StatsInterval time.Duration
	// Commands are the project's own maintenance commands beside
	// `loglevel` and `restart`: `<name>/maintenance/set/<key>` runs the
	// handler, such as a bridge's `report`, which cuts a diagnostic
	// report. A key must be one topic level that [topic.Safe] keeps; one
	// that is not, or that names `loglevel` or `restart`, is dropped with
	// a warning at construction, like a reserved key in Extra. Nil is
	// fine.
	Commands map[string]MaintenanceHandler

	// QoS applies to `info` and the stats. [QoSUnset] is QoS 0, as spec §4
	// asks for everything.
	QoS QoS
	// Logger receives the diagnostics. Nil means [slog.Default].
	Logger *slog.Logger
}

// MaintenanceHandler runs one of [InstanceConfig.Commands]. v is the payload
// normalised like any `set` (spec §5.3): `{"val":"x"}` and `x` are the same,
// and an empty payload never arrives. It runs on a worker of the command
// router, and ctx ends when it returns, so work that takes long — reading a
// device, writing a report — belongs on a goroutine of its own, under a
// context of the consumer's. The payload is peer data: whoever may
// publish on `<name>/maintenance/set/#` chose it.
type MaintenanceHandler func(ctx context.Context, v SetValue)

// Instance publishes what mqtt-smarthome 2.0 says about the running adapter
// itself rather than its items: the retained `<name>/info` (spec §6), and
// the maintenance topics (spec §7) — log level and restart commands, and the
// periodic process statistics.
//
// `<name>/connected` is not here: it is the Last Will, and the will belongs to
// [Runtime], whose [Runtime.SetConnected] moves it.
type Instance struct {
	tr       Transport
	cfg      InstanceConfig
	log      *slog.Logger
	qos      byte
	interval time.Duration
	extra    map[string]any
	commands map[string]MaintenanceHandler
	env      instanceEnv

	// now reads the clock for the restart latch; a test pins it.
	now func() time.Time
	// shutdown guards [InstanceConfig.Shutdown]: it runs once.
	shutdown sync.Once
	// unknown limits the warning for an unknown maintenance command.
	unknown noise
	// refused limits the warning for a refused restart, both reasons, and
	// the debug line for a restart already under way.
	refused noise
	// retainedDrop limits the debug line for a retained maintenance
	// command.
	retainedDrop noise
	// levelRejected, levelUnsupported and levelSet limit the loglevel
	// warnings, one per kind.
	levelRejected, levelUnsupported, levelSet noise
	// lastLevel is the level last applied plus one, zero before the first,
	// so the accepted level is said only when it changes.
	lastLevel atomic.Int64
}

// instanceEnv is what `info` and the stats read from the process, separate
// so a test can pin it.
type instanceEnv struct {
	host      func() (string, error)
	pid       int
	goVersion string
	statm     string
}

// processStart stands in for the process start time; package initialisation
// is the closest point this module can observe.
var processStart = time.Now()

// NewInstance builds an instance publisher. A nil transport or a config
// without a layout, name or version is a programming error and panics here,
// like every constructor in this package.
func NewInstance(tr Transport, cfg InstanceConfig) *Instance {
	if tr == nil {
		panic("publisher: nil transport")
	}
	if cfg.Layout == nil || cfg.Name == "" || cfg.Version == "" {
		panic("publisher: InstanceConfig needs Layout, Name and Version")
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Started.IsZero() {
		cfg.Started = processStart
	}
	switch {
	case cfg.RestartLatch == 0:
		cfg.RestartLatch = DefaultRestartLatch
	case cfg.RestartLatch < 0:
		cfg.RestartLatch = 0
	}
	interval := cfg.StatsInterval
	switch {
	case cfg.MaintenanceDisabled, interval < 0:
		interval = 0
	case interval == 0:
		interval = DefaultStatsInterval
	}
	extra := make(map[string]any, len(cfg.Extra))
	for k, v := range cfg.Extra {
		if reservedInfoKeys[k] {
			logger.Warn("publisher.instance.reserved_info_key",
				slog.String("key", k),
				slog.String("effect", "spec §6 forbids redefining it; the instance's own value is published"))
			continue
		}
		extra[k] = v
	}
	commands := make(map[string]MaintenanceHandler, len(cfg.Commands))
	for k, h := range cfg.Commands {
		if reservedCommands[k] || k == "" || topic.Safe(k) != k || h == nil {
			logger.Warn("publisher.instance.invalid_command",
				slog.String("key", k),
				slog.String("effect", "dropped: a project command is one safe topic level, has a handler, and is neither loglevel nor restart"))
			continue
		}
		commands[k] = h
	}
	return &Instance{
		tr:       tr,
		cfg:      cfg,
		log:      logger,
		qos:      resolveQoS("publisher.InstanceConfig.QoS", cfg.QoS, QoSAtMostOnce),
		interval: interval,
		extra:    extra,
		commands: commands,
		now:      time.Now,
		env: instanceEnv{
			host:      os.Hostname,
			pid:       os.Getpid(),
			goVersion: runtime.Version(),
			statm:     "/proc/self/statm",
		},
	}
}

// Maintenance reports whether the maintenance topics are enabled — the
// value `info.maintenance` carries.
func (i *Instance) Maintenance() bool { return !i.cfg.MaintenanceDisabled }

// Info renders the `<name>/info` document: `name`, `version`, `spec`, `go`
// (the runtime version — spec §6's "own key" for a runtime that is not
// Node), `host`, `pid`, `started` (ISO 8601, milliseconds, UTC),
// `maintenance`, and the project's extra fields — [InstanceConfig.Extra],
// then [InstanceConfig.ExtraFunc] resolved now.
func (i *Instance) Info() ([]byte, error) {
	doc := make(map[string]any, len(i.extra)+len(reservedInfoKeys))
	for k, v := range i.extra {
		doc[k] = v
	}
	if i.cfg.ExtraFunc != nil {
		for k, v := range i.cfg.ExtraFunc() {
			if reservedInfoKeys[k] {
				i.log.Warn("publisher.instance.reserved_info_key",
					slog.String("key", k),
					slog.String("effect", "spec §6 forbids redefining it; the instance's own value is published"))
				continue
			}
			doc[k] = v
		}
	}
	doc["name"] = i.cfg.Name
	doc["version"] = i.cfg.Version
	doc["spec"] = SpecVersion
	doc["go"] = i.env.goVersion
	if host, err := i.env.host(); err == nil && host != "" {
		doc["host"] = host
	}
	doc["pid"] = i.env.pid
	doc["started"] = i.cfg.Started.UTC().Format("2006-01-02T15:04:05.000Z07:00")
	doc["maintenance"] = i.Maintenance()
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("publisher: marshal info: %w", err)
	}
	return b, nil
}

// AnnounceInfo publishes `<name>/info`, retained. Call it on every broker
// (re)connect, beside [Runtime.AnnounceOnline] (spec §6).
func (i *Instance) AnnounceInfo(ctx context.Context) error {
	body, err := i.Info()
	if err != nil {
		return err
	}
	if err := i.tr.Publish(ctx, i.cfg.Layout.Info(), body, i.qos, true); err != nil {
		return fmt.Errorf("publisher: publish info: %w", err)
	}
	return nil
}

// Register routes `<name>/maintenance/set/#` on r, the consumer's command
// router, so maintenance commands share its subscription QoS and its
// workers. It registers nothing when maintenance is disabled.
//
//   - `loglevel` takes error, warn, info or debug, in any case, onto
//     [InstanceConfig.SetLogLevel]. Not persisted. Its payload is normalised
//     like any `set` (spec §5.3), so `{"val":"debug"}` works and an empty
//     one is ignored.
//   - `restart` calls [InstanceConfig.Shutdown] when
//     [InstanceConfig.Supervised] answers true, and is refused at warn
//     otherwise, and within [InstanceConfig.RestartLatch] of the start.
//     Any payload fires it, the empty one included. Shutdown runs once; a
//     later restart is ignored.
//   - A key of [InstanceConfig.Commands] runs its handler with the payload
//     normalised like any `set`; an empty one is ignored.
//   - Anything else under `maintenance/set/` is logged at warn and ignored
//     (spec §7).
//
// Each of these warnings is limited per kind — the first ten, then one in
// every thousand, each with its running count — and an accepted level is
// logged only when it differs from the last one applied; a level above warn
// is logged before it applies, so its line is not hidden by it. Topics and payloads
// in them are cut to a few hundred bytes.
//
// Restart is the one `set`-shaped topic that accepts an empty payload, and on
// purpose: spec §7 gives its payload as "any", so a management tool such as
// hobbyquaker/she may send none. Normalising it like a `set` would drop that
// restart. The cost is that a live subscriber also receives the empty message
// somebody publishes to clear a retained restart topic; that is accepted,
// because the restart only happens behind the consumer's Supervised answer,
// and Shutdown runs once.
//
// Retained messages are ignored on every maintenance topic, whatever the
// router's own [CommandConfig.DeliverRetained] says: a retained restart
// would otherwise restart the instance on every reconnect.
func (i *Instance) Register(r *CommandRouter) error {
	if !i.Maintenance() {
		return nil
	}
	// handle rather than Handle: [CommandConfig.NormalizeSet] would drop the
	// empty restart before it got here.
	return r.handle(i.cfg.Layout.Maintenance(topic.FunctionSet)+"/#",
		func(ctx context.Context, cmd Command) { i.handleMaintenance(ctx, r, cmd) })
}

func (i *Instance) handleMaintenance(ctx context.Context, r *CommandRouter, cmd Command) {
	if cmd.Retained {
		if n, ok := i.retainedDrop.tick(); ok {
			i.log.Debug("publisher.maintenance.retained_drop", peerAttr("topic", cmd.Topic), slog.Uint64("count", n))
		}
		return
	}
	switch cmd.Remainder {
	case "loglevel":
		if v, ok := r.parseSet(cmd); ok {
			i.setLogLevel(cmd, v)
		}
	case "restart":
		i.restart(cmd)
	default:
		if h, ok := i.commands[cmd.Remainder]; ok {
			if v, ok := r.parseSet(cmd); ok {
				h(ctx, v)
			}
			return
		}
		if n, ok := i.unknown.tick(); ok {
			i.log.Warn("publisher.maintenance.unknown",
				peerAttr("topic", cmd.Topic), peerAttr("payload", string(cmd.Payload)),
				slog.Uint64("count", n))
		}
	}
}

func (i *Instance) setLogLevel(cmd Command, v SetValue) {
	var level slog.Level
	switch strings.ToLower(v.Text) {
	case "error":
		level = slog.LevelError
	case "warn":
		level = slog.LevelWarn
	case "info":
		level = slog.LevelInfo
	case "debug":
		level = slog.LevelDebug
	default:
		if n, ok := i.levelRejected.tick(); ok {
			i.log.Warn("publisher.maintenance.loglevel_rejected",
				peerAttr("topic", cmd.Topic), peerAttr("payload", string(cmd.Payload)),
				slog.Uint64("count", n))
		}
		return
	}
	if i.cfg.SetLogLevel == nil {
		if n, ok := i.levelUnsupported.tick(); ok {
			i.log.Warn("publisher.maintenance.loglevel_unsupported",
				peerAttr("topic", cmd.Topic), slog.Uint64("count", n))
		}
		return
	}
	// A level above warn hides the line that reports it, so that line goes out
	// first; for any other level it goes out once the level applies, since the
	// one before may have hidden it.
	if level > slog.LevelWarn {
		i.logLevelChange(level, v)
		i.cfg.SetLogLevel(level)
		return
	}
	i.cfg.SetLogLevel(level)
	i.logLevelChange(level, v)
}

// logLevelChange reports an accepted level: on a change only, and limited,
// because the same level again changes nothing worth a line.
func (i *Instance) logLevelChange(level slog.Level, v SetValue) {
	if i.lastLevel.Swap(int64(level)+1) == int64(level)+1 {
		return
	}
	if n, ok := i.levelSet.tick(); ok {
		i.log.Warn("publisher.maintenance.loglevel",
			slog.String("level", strings.ToLower(v.Text)), slog.Uint64("count", n))
	}
}

func (i *Instance) restart(cmd Command) {
	if i.cfg.Shutdown == nil || i.cfg.Supervised == nil || !i.cfg.Supervised() {
		// Limited, as the latch branch below.
		if n, ok := i.refused.tick(); ok {
			i.log.Warn("publisher.maintenance.restart_refused",
				peerAttr("topic", cmd.Topic),
				slog.String("reason", "not known to run under a supervisor that restarts it after a clean exit"),
				slog.Uint64("count", n))
		}
		return
	}
	if age := i.now().Sub(i.cfg.Started); age < i.cfg.RestartLatch {
		// Limited: a publisher can repeat it at line rate for the latch.
		if n, ok := i.refused.tick(); ok {
			i.log.Warn("publisher.maintenance.restart_refused",
				peerAttr("topic", cmd.Topic),
				slog.String("reason", "within the restart latch after the start"),
				slog.Duration("latch", i.cfg.RestartLatch), slog.Uint64("count", n))
		}
		return
	}
	fired := false
	i.shutdown.Do(func() {
		fired = true
		i.log.Warn("publisher.maintenance.restart", peerAttr("topic", cmd.Topic))
		go i.cfg.Shutdown()
	})
	if !fired {
		if n, ok := i.refused.tick(); ok {
			i.log.Debug("publisher.maintenance.restart_pending", peerAttr("topic", cmd.Topic), slog.Uint64("count", n))
		}
	}
}

// ErrMaintenanceDisabled is returned by [Instance.PublishMaintenance] when
// [InstanceConfig.MaintenanceDisabled] switched the maintenance topics off.
var ErrMaintenanceDisabled = errors.New("publisher: maintenance topics are disabled")

// PublishMaintenance publishes body on `<name>/maintenance/<item...>`,
// retained, at the instance's QoS: a project's own maintenance document
// beside `stats`, such as the head of a bridge's last diagnostic report at
// `maintenance/report`. An empty body clears the retained document.
//
// The item must have at least one level, each one that [topic.Safe] keeps,
// and must not start with `set` or `stats`, which the instance owns. It
// returns [ErrMaintenanceDisabled] when maintenance is off, so nothing
// appears under a tree `info.maintenance` says is absent.
func (i *Instance) PublishMaintenance(ctx context.Context, body []byte, item ...string) error {
	if !i.Maintenance() {
		return ErrMaintenanceDisabled
	}
	if len(item) == 0 || reservedItems[item[0]] {
		return fmt.Errorf("publisher: maintenance item %q is not the project's", strings.Join(item, "/"))
	}
	for _, s := range item {
		if s == "" || topic.Safe(s) != s {
			return fmt.Errorf("publisher: maintenance item %q is not a safe topic path", strings.Join(item, "/"))
		}
	}
	if err := i.tr.Publish(ctx, i.cfg.Layout.Maintenance(item...), body, i.qos, true); err != nil {
		return fmt.Errorf("publisher: publish maintenance/%s: %w", strings.Join(item, "/"), err)
	}
	return nil
}

// LevelVarSetter adapts a [slog.LevelVar] to [InstanceConfig.SetLogLevel].
func LevelVarSetter(v *slog.LevelVar) func(slog.Level) {
	return v.Set
}

// ErrStatsOff is returned by [Instance.RunStats] when there is nothing to
// run: maintenance is disabled or the interval is [StatsOff].
var ErrStatsOff = errors.New("publisher: maintenance stats are off")

// RunStats publishes `<name>/maintenance/stats`, retained, once at start and
// then every interval until ctx ends, and returns ctx's error. A publish that
// fails — the broker is away — is logged at debug and retried at the next
// tick; the topic is retained, so a reconnect needs no extra publish.
//
// The document carries `rss` (resident set size from /proc on Linux; elsewhere
// the Go runtime's mapped-and-not-released memory, so the field is always
// there), `heapUsed` and `heapTotal` (runtime/metrics), `cpu`
// (percent of one core since the previous sample, where the platform reports
// process CPU time), `uptime` (seconds) and `ts` (milliseconds). There is no
// `eventLoopLag`: Go has no event loop.
func (i *Instance) RunStats(ctx context.Context) error {
	if i.interval <= 0 {
		return ErrStatsOff
	}
	sampler := newStatsSampler(i.cfg.Started, i.env.statm)
	ticker := time.NewTicker(i.interval)
	defer ticker.Stop()
	for {
		i.publishStats(ctx, sampler, time.Now())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (i *Instance) publishStats(ctx context.Context, s *statsSampler, now time.Time) {
	body, err := json.Marshal(s.sample(now))
	if err != nil {
		i.log.Warn("publisher.maintenance.stats", slog.String("err", err.Error()))
		return
	}
	if err := i.tr.Publish(ctx, i.cfg.Layout.Maintenance("stats"), body, i.qos, true); err != nil {
		i.log.Debug("publisher.maintenance.stats", slog.String("err", err.Error()))
	}
}
