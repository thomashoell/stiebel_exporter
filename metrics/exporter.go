// Package metrics polls the heat pump over the CAN bus and exports the responses as Prometheus metrics.
package metrics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/brutella/can"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

const (
	// publishRetries is the number of retries if a request can't be published on the bus.
	publishRetries = 3
	// publishBackoff is multiplied with the retry number to get the delay before a retry.
	publishBackoff = 100 * time.Millisecond
	// requestGap is the pause after each request, to not flood the bus.
	requestGap = 50 * time.Millisecond
)

// Exporter requests values from the heat pump and updates the metrics from the responses.
type Exporter struct {
	bus      stiebel.Publisher
	logger   *slog.Logger
	gauges   *gauges
	controls *controls
	clock    *managerClock
	units    []*unit
	// sender is the CAN ID the requests are sent with; responses addressed to it are the exporter's
	sender uint16
	// requestGap and publishBackoff are fields so tests can shorten them
	requestGap     time.Duration
	publishBackoff time.Duration

	// testInterval is the interval of the test index polls, 0 if they are disabled
	testInterval time.Duration

	responses     *prometheus.CounterVec
	lastResponse  *prometheus.GaugeVec
	publishErrors prometheus.Counter
}

// Option configures an Exporter.
type Option func(*Exporter)

// WithTestMetrics additionally requests the experimental test indexes (see testIndexes) from all units every
// interval and exports them as test_stiebel_register_value.
func WithTestMetrics(interval time.Duration) Option {
	return func(e *Exporter) {
		e.testInterval = interval
	}
}

// WithSenderID sets the CAN ID the exporter sends its requests with (default stiebel.PC, 0x680).
func WithSenderID(id uint16) Option {
	return func(e *Exporter) {
		e.sender = id
	}
}

// WithManagerLocation sets the time zone of the manager's clock for stiebel_manager_clock_offset_seconds; the
// default is the local time zone. A nil location is ignored.
func WithManagerLocation(loc *time.Location) Option {
	return func(e *Exporter) {
		if loc != nil {
			e.clock.tracker = stiebel.NewClockTracker(loc)
		}
	}
}

// New creates an Exporter that sends its requests to bus and registers its metrics with reg.
func New(reg prometheus.Registerer, bus stiebel.Publisher, logger *slog.Logger, opts ...Option) (*Exporter, error) {
	g := newGauges()
	e := &Exporter{
		bus:            bus,
		logger:         logger,
		gauges:         g,
		controls:       newControls(),
		sender:         stiebel.PC,
		clock:          newManagerClock(),
		units:          newUnits(g),
		requestGap:     requestGap,
		publishBackoff: publishBackoff,
		responses: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "exporter",
			Name:      "responses_total",
			Help:      "Responses received from the heat pump, by unit.",
		}, []string{"unit"}),
		lastResponse: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "exporter",
			Name:      "last_response_timestamp_seconds",
			Help:      "Unix time of the last response received from the heat pump, by unit.",
		}, []string{"unit"}),
		publishErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "exporter",
			Name:      "publish_errors_total",
			Help:      "Requests that could not be published on the CAN bus, even after retrying.",
		}),
	}

	for _, opt := range opts {
		opt(e)
	}

	collectors := append(g.collectors(), e.responses, e.lastResponse, e.publishErrors)
	collectors = append(collectors, e.controls.collectors()...)
	collectors = append(collectors, e.clock.offset)
	if e.testInterval > 0 {
		listenOnly := newTestUnits()
		e.units = append(e.units, listenOnly...)
		testValues := newTestValues()
		for _, u := range e.units {
			if slices.Contains(testUnits, u.name) {
				u.addTestIndexes(testValues)
			}
		}
		// they don't answer requests (2026-11-26): only their responses to other participants are picked up
		for _, u := range listenOnly {
			u.testPolled = nil
		}
		collectors = append(collectors, testValues)
	}
	for _, c := range collectors {
		if err := reg.Register(c); err != nil {
			return nil, err
		}
	}

	return e, nil
}

// HandleFrame updates the metrics from a response frame and from the writes that carry control values or the
// manager's time. Other frames are ignored.
func (e *Exporter) HandleFrame(frm can.Frame) {
	length := min(int(frm.Length), len(frm.Data))
	msg, err := stiebel.ParseMessage(frm.Data[:length])
	if err != nil {
		e.logger.Debug("ignoring frame", "frame", stiebel.FormatFrame(frm), "error", err)
		return
	}
	if msg.Type == stiebel.Write {
		// writes between the manager and the heat module carry the control values (control.go)
		sender := uint16(frm.ID) //nolint:gosec // CAN IDs of the heat pump are 11 bit
		e.controls.handleWrite(e.logger, sender, msg)
		// the manager broadcasts its time as writes (clock.go)
		e.clock.handleWrite(sender, msg)
		return
	}
	if msg.Type != stiebel.Response {
		return
	}

	u := e.unit(uint16(frm.ID)) //nolint:gosec // CAN IDs of the heat pump are 11 bit
	if u == nil {
		e.logger.Debug("response from unknown sender", "frame", stiebel.FormatFrame(frm))
		return
	}

	e.responses.WithLabelValues(u.name).Inc()
	e.lastResponse.WithLabelValues(u.name).SetToCurrentTime()

	logger := e.logger.With("unit", u.name, "index", formatIndex(msg.Index))

	// indexes missing in the Elster table are only exported as test values, decoded as plain 16 bit integers
	typ := stiebel.TypeNone
	if r := stiebel.Reading(msg.Index); r != nil {
		typ = r.Type
		logger = logger.With("name", r.Name)
	}

	setter, ok := u.setters[msg.Index]
	if !ok {
		logger.Debug("index not exported", "frame", stiebel.FormatFrame(frm))
		return
	}
	// The same index can answer differently depending on who asks: the heat module reports SOFTWARE_NUMMER 446 to
	// the exporter and 70 to the manager, which polls it every 10 s (candump 2026-11-28). Indexes the exporter
	// requests itself therefore only take the answers addressed to it; others are still picked up passively.
	if msg.Receiver != e.sender && u.requests(msg.Index) {
		logger.Debug("ignoring response to another participant", "receiver", fmt.Sprintf("0x%03X", msg.Receiver))
		return
	}

	val, err := stiebel.DecodeFloat(msg.Value, typ)
	if errors.Is(err, stiebel.ErrNoValue) {
		logger.Debug("heat pump has no value")
		return
	}
	if err != nil {
		logger.Warn("cannot decode value", "frame", stiebel.FormatFrame(frm), "error", err)
		return
	}

	setter(val)
}

// Run requests the values of all polled indexes every interval until ctx is canceled. With test metrics, the test
// indexes are requested after the regular ones, once per test interval.
func (e *Exporter) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var lastTestPoll time.Time
	for {
		e.Poll(ctx)
		if e.testInterval > 0 && time.Since(lastTestPoll) >= e.testInterval {
			lastTestPoll = time.Now()
			e.PollTest(ctx)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Poll requests the values of all polled indexes once.
func (e *Exporter) Poll(ctx context.Context) {
	e.poll(ctx, func(u *unit) []uint16 { return u.polled })
}

// PollTest requests the values of all test indexes once.
func (e *Exporter) PollTest(ctx context.Context) {
	e.poll(ctx, func(u *unit) []uint16 { return u.testPolled })
}

func (e *Exporter) poll(ctx context.Context, indexes func(*unit) []uint16) {
	for _, u := range e.units {
		for _, index := range indexes(u) {
			if err := e.request(ctx, u.id, index); err != nil {
				if ctx.Err() != nil {
					return
				}
				e.publishErrors.Inc()
				e.logger.Error("cannot request value", "unit", u.name, "index", formatIndex(index), "error", err)
			}
			if !sleep(ctx, e.requestGap) {
				return
			}
		}
	}
}

// request publishes a request frame, retrying with an increasing delay if that fails.
func (e *Exporter) request(ctx context.Context, receiver uint16, index uint16) error {
	frm := stiebel.RequestFrame(e.sender, receiver, index)

	err := e.bus.Publish(frm)
	for retry := 1; err != nil && retry <= publishRetries; retry++ {
		e.logger.Warn("cannot publish frame on the CAN bus, backing off", "retry", retry, "error", err)
		if !sleep(ctx, time.Duration(retry)*e.publishBackoff) {
			return ctx.Err()
		}
		err = e.bus.Publish(frm)
	}

	return err
}

func (e *Exporter) unit(id uint16) *unit {
	for _, u := range e.units {
		if u.id == id {
			return u
		}
	}
	return nil
}

// sleep waits for d and returns false if ctx was canceled before.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func formatIndex(index uint16) string {
	return fmt.Sprintf("0x%04X", index)
}
