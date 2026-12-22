// stiebel_exporter reads values from a Stiebel Eltron heat pump over the CAN bus and exports them as
// Prometheus metrics.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"
	_ "time/tzdata" // -manager-timezone must work on hosts without a time zone database

	"github.com/brutella/can"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/thomashoell/stiebel_exporter/metrics"
	"github.com/thomashoell/stiebel_exporter/stiebel"
	"github.com/thomashoell/stiebel_exporter/web"
)

// set by the build (-ldflags "-X main.gitTag=... -X main.gitCommit=...")
var (
	gitTag    = "dev"
	gitCommit = "unknown"
)

type config struct {
	device       string
	listen       string
	interval     time.Duration
	logLevel     slog.Level
	showVersion  bool
	testMetrics  bool
	testInterval time.Duration
	// experimental write (write.go)
	setOperatingMode string
	writeReceiver    uint16
	dryRun           bool
	webWrite         bool
	senderID         uint16 // CAN ID the exporter sends with
	clockSync        bool
	logFrames        bool
	// managerLocation is the time zone of the manager's clock
	managerLocation *time.Location
}

func parseFlags(args []string, output io.Writer) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("stiebel_exporter", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.StringVar(&cfg.device, "device", "can0", "CAN interface connected to the heat pump")
	fs.StringVar(&cfg.listen, "listen", ":9000", "address of the metrics endpoint")
	fs.DurationVar(&cfg.interval, "interval", 10*time.Second, "interval between two polls of the heat pump")
	fs.TextVar(&cfg.logLevel, "log-level", slog.LevelInfo, "log level (debug, info, warn, error)")
	fs.BoolVar(&cfg.showVersion, "version", false, "print the version and exit")
	fs.BoolVar(&cfg.testMetrics, "test-metrics", false,
		"also request experimental, unverified values and export them as test_stiebel_register_value")
	fs.DurationVar(&cfg.testInterval, "test-interval", time.Minute, "interval between two polls of the test values")
	fs.StringVar(&cfg.setOperatingMode, "set-operating-mode", "",
		"experimental: set the operating mode once (e.g. Eco-Betrieb), read it back and exit")
	// the control panel (0x100) writes the operating mode to the manager (candump 2026-11-26)
	receiver := fs.Uint("write-receiver", uint(stiebel.Manager), "CAN ID the write is sent to (0x480 or 0x180, both addresses of the manager)")
	fs.BoolVar(&cfg.dryRun, "dry-run", false, "with -set-operating-mode: only print the frame, send nothing")
	fs.BoolVar(&cfg.logFrames, "log-frames", false,
		"log every CAN frame decoded (sender, receiver, type, index, value) for register analysis; ~10 lines/s")
	fs.BoolVar(&cfg.webWrite, "web-write", false,
		"experimental: allow changing the operating mode and setting the manager's clock in the web UI "+
			"(no authentication yet)")

	fs.BoolVar(&cfg.clockSync, "clock-sync", false,
		"set the manager's clock to the system clock whenever it is off by more than a minute")
	timezone := fs.String("manager-timezone", "Local",
		"time zone of the manager's clock (IANA name, e.g. Europe/Berlin), for stiebel_manager_clock_offset_seconds "+
			"and setting the clock; Local is the time zone of this host")

	sender := fs.Uint("sender-id", uint(stiebel.PC),
		"CAN ID the exporter sends its requests and writes with (0x680–0x6FF, the PC/ComfortSoft addresses); "+
			"an internal component of the heat pump also uses 0x680")

	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if fs.NArg() > 0 {
		return cfg, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if cfg.interval <= 0 {
		return cfg, fmt.Errorf("interval must be positive, got %s", cfg.interval)
	}
	if cfg.testInterval <= 0 {
		return cfg, fmt.Errorf("test interval must be positive, got %s", cfg.testInterval)
	}
	if *receiver != uint(stiebel.Kessel) && *receiver != uint(stiebel.Manager) {
		return cfg, fmt.Errorf("write receiver must be 0x180 or 0x480, got 0x%X", *receiver)
	}
	cfg.writeReceiver = uint16(*receiver)
	if *sender < 0x680 || *sender > 0x6FF {
		return cfg, fmt.Errorf("sender ID must be within 0x680–0x6FF, got 0x%X", *sender)
	}
	cfg.senderID = uint16(*sender)
	loc, err := time.LoadLocation(*timezone)
	if err != nil || *timezone == "" {
		return cfg, fmt.Errorf("manager time zone %q is not a known time zone", *timezone)
	}
	cfg.managerLocation = loc
	return cfg, nil
}

func main() {
	cfg, err := parseFlags(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		os.Exit(2)
	}
	if cfg.showVersion {
		fmt.Printf("stiebel_exporter %s (commit %s, %s)\n", gitTag, gitCommit, runtime.Version())
		return
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.logLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.setOperatingMode != "" {
		if err := runSetOperatingMode(ctx, cfg, os.Stdout, logger); err != nil {
			logger.Error("setting the operating mode failed", "error", err)
			os.Exit(1)
		}
		return
	}

	if err := run(ctx, cfg, logger); err != nil {
		logger.Error("exporter failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config, logger *slog.Logger) error {
	logger.Info("starting stiebel_exporter", "version", gitTag, "commit", gitCommit, "device", cfg.device)

	bus, err := can.NewBusForInterfaceWithName(cfg.device)
	if err != nil {
		return fmt.Errorf("cannot open CAN interface %s: %w", cfg.device, err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.listen)
	if err != nil {
		return err
	}

	return serve(ctx, cfg, logger, bus, ln)
}

// serve exports the metrics on ln and polls the heat pump over bus until ctx is canceled or an error occurs.
func serve(ctx context.Context, cfg config, logger *slog.Logger, bus *can.Bus, ln net.Listener) error {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		buildInfo(),
	)

	opts := []metrics.Option{metrics.WithManagerLocation(cfg.managerLocation), metrics.WithSenderID(cfg.senderID)}
	if cfg.testMetrics {
		opts = append(opts, metrics.WithTestMetrics(cfg.testInterval))
		logger.Info("experimental test metrics enabled", "interval", cfg.testInterval)
	}
	exporter, err := metrics.New(reg, bus, logger, opts...)
	if err != nil {
		return err
	}
	bus.SubscribeFunc(exporter.HandleFrame)
	if cfg.logFrames {
		bus.SubscribeFunc(frameLogger(logger))
		logger.Info("logging every CAN frame (-log-frames)")
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var setter web.ModeSetter
	var clock web.ClockSetter
	var syncer *clockSyncer
	if cfg.webWrite || cfg.clockSync {
		syncer = newClockSyncer(ctx, bus, cfg.senderID, cfg.writeReceiver, cfg.managerLocation,
			exporter.ManagerClockOffset, logger)
	}
	if cfg.clockSync {
		watcher := newClockWatcher(syncer.SyncClock, func() (time.Duration, time.Time, bool) {
			offset, ok := exporter.ManagerClockOffset()
			return offset, exporter.ManagerClockUpdated(), ok
		}, logger)
		go watcher.run(ctx, clockSyncCheck)
		logger.Info("keeping the manager's clock in sync (-clock-sync)", "threshold", clockSyncThreshold.String(),
			"receiver", fmt.Sprintf("0x%03X", cfg.writeReceiver), "timezone", cfg.managerLocation.String())
	}
	if cfg.webWrite {
		setter = newModeWriter(bus, cfg.senderID, cfg.writeReceiver, 3*time.Second, 3*time.Second, logger)
		clock = syncer
		logger.Warn("the web UI can change the operating mode and set the manager's clock, without authentication",
			"receiver", fmt.Sprintf("0x%03X", cfg.writeReceiver))
	}

	srv := &http.Server{
		Handler:           newHandler(reg, logger, setter, clock),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
	}

	errs := make(chan error, 2)

	go func() {
		logger.Info("listening", "address", ln.Addr().String())
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			errs <- fmt.Errorf("metrics endpoint: %w", err)
		}
	}()

	go func() {
		// returns when the bus is disconnected or reading from the interface fails
		err := bus.ConnectAndPublish()
		if ctx.Err() == nil {
			errs <- fmt.Errorf("CAN bus closed: %w", err)
		}
	}()

	polled := make(chan struct{})
	go func() {
		defer close(polled)
		logger.Info("starting to poll the heat pump", "interval", cfg.interval)
		exporter.Run(ctx, cfg.interval)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down")
		err = nil
	case err = <-errs:
	}

	cancel()
	<-polled

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	return errors.Join(err, srv.Shutdown(shutdownCtx), bus.Disconnect())
}

func newHandler(reg *prometheus.Registry, logger *slog.Logger, setter web.ModeSetter, clock web.ClockSetter,
) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{
		ErrorHandling: promhttp.HTTPErrorOnError,
	}))
	web.Register(mux, reg, web.Info{Version: gitTag, Commit: gitCommit}, logger, setter, clock)
	return mux
}

func buildInfo() prometheus.Collector {
	g := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: "stiebel",
		Subsystem: "exporter",
		Name:      "build_info",
		Help:      "Version of stiebel_exporter, always 1.",
	}, []string{"version", "revision", "goversion"})
	g.WithLabelValues(gitTag, gitCommit, runtime.Version()).Set(1)
	return g
}
